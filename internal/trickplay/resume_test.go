package trickplay

import (
	"bytes"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"lex/internal/fftest"
	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/store"
)

func writeSheet(t *testing.T, dir string, n int, data []byte) {
	t.Helper()
	if err := os.WriteFile(Sheet(dir, n), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

var whole = []byte{0xFF, 0xD8, 1, 2, 3, 0xFF, 0xD9}

// Finished sheets are kept; the one FFmpeg was writing when it was stopped
// (cut short), and anything after a gap, are removed; other settings start
// over.
func TestResumeFrom(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "7-100.tmp")
	p := params{Interval: 10, Width: 240, Height: 136}

	if n, err := resumeFrom(tmp, p); err != nil || n != 0 {
		t.Fatalf("fresh: %d, %v", n, err)
	}
	writeSheet(t, tmp, 1, whole)
	writeSheet(t, tmp, 2, whole)
	writeSheet(t, tmp, 3, whole[:4]) // cut short
	writeSheet(t, tmp, 5, whole)     // after a gap
	if n, err := resumeFrom(tmp, p); err != nil || n != 2 {
		t.Fatalf("resume: %d, %v; want 2", n, err)
	}
	for _, k := range []int{3, 5} {
		if _, err := os.Stat(Sheet(tmp, k)); !os.IsNotExist(err) {
			t.Fatalf("sheet %d kept", k)
		}
	}
	if n, _ := resumeFrom(tmp, p); n != 2 {
		t.Fatalf("second look: %d, want 2", n)
	}

	p.Width = 320
	if n, err := resumeFrom(tmp, p); err != nil || n != 0 {
		t.Fatalf("new settings: %d, %v; want 0", n, err)
	}
	if _, err := os.Stat(Sheet(tmp, 1)); !os.IsNotExist(err) {
		t.Fatal("sheets from other settings kept")
	}
}

// resumeFixture makes a clip whose frames show the time (so a sheet that
// resumed at the wrong place wouldn't match), with a keyframe every second:
// 8 sheets of 100 two-second thumbnails. ref is its sheets made straight
// through; newGen makes generators with an empty preview folder.
func resumeFixture(t *testing.T) (f *store.File, ref *Meta, refDir string, newGen func() *Generator) {
	t.Helper()
	fftest.Need(t)
	const dur = 1600
	src := filepath.Join(t.TempDir(), "clip.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=s=160x90:r=4:d="+strconv.Itoa(dur),
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "4", "-keyint_min", "4", "-sc_threshold", "0", src).CombinedOutput()
	if err != nil {
		t.Fatalf("make clip: %v %s", err, out)
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.UpdateConfig(func(c *store.Config) error { c.TrickplayInterval, c.TrickplayWidth = 2, 160; return nil }); err != nil {
		t.Fatal(err)
	}
	f = &store.File{ID: 1, Mtime: 1, Path: src, Duration: dur,
		Info: &store.MediaInfo{Streams: []store.Stream{{Index: 0, Type: "video", Codec: "h264", Width: 160, Height: 90}}}}
	newGen = func() *Generator {
		return &Generator{st: st, log: logx.New(10, false), ffmpeg: "ffmpeg", dir: t.TempDir(), failed: map[int64]time.Time{}}
	}
	g := newGen()
	if err := g.generate(f, false); err != nil {
		t.Fatal(err)
	}
	if ref, refDir, err = g.Meta(f); err != nil {
		t.Fatal(err)
	}
	return f, ref, refDir, newGen
}

// sameSheets checks g's finished previews of f against the straight run's.
func sameSheets(t *testing.T, g *Generator, f *store.File, ref *Meta, refDir string) string {
	t.Helper()
	meta, dir, err := g.Meta(f)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Sheets != ref.Sheets || meta.Count != ref.Count {
		t.Fatalf("resumed: %d sheets, %d thumbnails; straight through: %d, %d", meta.Sheets, meta.Count, ref.Sheets, ref.Count)
	}
	for n := 1; n <= meta.Sheets; n++ {
		if d := sheetDiff(t, Sheet(dir, n), Sheet(refDir, n)); d > 4 {
			t.Errorf("sheet %d differs from the straight run by %.1f on average", n, d)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, paramsFile)); !os.IsNotExist(err) {
		t.Error("params.json left in the finished folder")
	}
	return dir
}

// A generation stopped for playback carries on afterwards and ends with the
// same sheets as one that ran straight through.
func TestGenerateResumesAfterPlayback_FFmpeg(t *testing.T) {
	f, ref, refDir, newGen := resumeFixture(t)
	defer func(p time.Duration) { proc.YieldEvery = p }(proc.YieldEvery)
	proc.YieldEvery = 5 * time.Millisecond

	// Playback starts once the first sheet is written, and ends at the pause.
	g := newGen()
	tmp := g.fileDir(f) + ".tmp"
	playing := true
	g.Busy = func() bool { return playing && wholeJPEG(Sheet(tmp, 1)) }
	paused := false
	for i := 0; i < 10; i++ {
		err := g.generate(f, false)
		if err == errPaused {
			paused, playing = true, false
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	// It stops 1/8 of the way in, so this means pausing is broken.
	if !paused {
		t.Fatal("FFmpeg finished before playback could stop it")
	}
	sameSheets(t, g, f, ref, refDir)
}

// After a stop that left sheets 1–3 and a fourth cut short, the next run
// keeps 1–3 (FFmpeg seeks past them) and makes the rest.
func TestGenerateResumesAfterLastWholeSheet_FFmpeg(t *testing.T) {
	f, ref, refDir, newGen := resumeFixture(t)
	g := newGen()
	tmp := g.fileDir(f) + ".tmp"
	if n, err := resumeFrom(tmp, params{Interval: 2, Width: 160, Height: 90}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	for n := 1; n <= 4; n++ {
		b, err := os.ReadFile(Sheet(refDir, n))
		if err != nil {
			t.Fatal(err)
		}
		if n == 4 {
			b = b[:len(b)/2]
		}
		writeSheet(t, tmp, n, b)
	}
	kept, _ := os.Stat(Sheet(tmp, 1))
	if err := g.generate(f, false); err != nil {
		t.Fatal(err)
	}
	dir := sameSheets(t, g, f, ref, refDir)
	if st, _ := os.Stat(Sheet(dir, 1)); !st.ModTime().Equal(kept.ModTime()) {
		t.Error("sheet 1 was made again")
	}
}

// sheetDiff is the mean absolute difference of two sheets' pixels (0–255).
func sheetDiff(t *testing.T, a, b string) float64 {
	t.Helper()
	load := func(p string) []byte {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		r := img.Bounds()
		out := make([]byte, 0, r.Dx()*r.Dy())
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				c, _, _, _ := img.At(x, y).RGBA()
				out = append(out, byte(c>>8))
			}
		}
		return out
	}
	pa, pb := load(a), load(b)
	if len(pa) != len(pb) {
		t.Fatalf("%s and %s differ in size", a, b)
	}
	var sum float64
	for i := range pa {
		d := float64(pa[i]) - float64(pb[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return sum / float64(len(pa))
}

// The cleanup sweep keeps a paused generation while its file is unchanged,
// so the sheets it finished are still there to resume from.
func TestSweepKeepsPausedGeneration(t *testing.T) {
	g := &Generator{dir: t.TempDir()}
	f := &store.File{ID: 7, Mtime: 100}
	tmp := g.fileDir(f) + ".tmp"
	if _, err := resumeFrom(tmp, params{Interval: 10, Width: 240, Height: 136}); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if n := g.Sweep(map[int64]int64{7: 100}, future); n != 0 {
		t.Fatalf("swept %d with the file unchanged", n)
	}
	if n := g.Sweep(map[int64]int64{7: 200}, future); n != 1 {
		t.Fatalf("swept %d after the file changed, want 1", n)
	}
}
