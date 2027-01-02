package stream

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/fftest"
	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/quiet"
	"lex/internal/store"
)

// newConverter has f in its database. busy says that something plays.
func newConverter(t *testing.T, f *store.File) (c *Converter, busy *atomic.Bool) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "lex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := st.Config()
	cfg.VideoEncoder, cfg.X264Preset, cfg.HWDecode, cfg.QuietHours = "libx264", "ultrafast", false, false
	if _, err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	busy = &atomic.Bool{}
	c = &Converter{St: st, Log: logx.New(10, false), FF: FFInfo{Path: "ffmpeg", Encoders: []string{"libx264"}}, Dir: filepath.Join(t.TempDir(), "offline"),
		Slots: &Transcodes{}, Source: store.Source{Busy: busy.Load}}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	every := proc.YieldEvery
	proc.YieldEvery = 50 * time.Millisecond
	t.Cleanup(func() { proc.YieldEvery = every })
	return c, busy
}

func want(t *testing.T, c *Converter, f *store.File, kbps int) (*copyJob, CopyStatus) {
	t.Helper()
	st, err := c.Want(f, kbps, 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	return c.jobs[CopySpec{f.ID, f.Mtime, kbps, 1}.name()], st
}

// checkCopy checks that a copy starts at 0, has all of the film in order,
// and its sound next to its picture.
func checkCopy(t *testing.T, path, codec string, frames int) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", path).Output()
	if got := strings.Fields(string(out)); err != nil || len(got) != 2 || got[0] != codec || got[1] != "aac" {
		t.Fatalf("streams = %q %v, want %s and aac", got, err, codec)
	}
	v, a := packetTimes(t, path, "v:0"), packetTimes(t, path, "a:0")
	if len(v) != frames || math.Abs(v[0]) > .1 || math.Abs(a[0]) > .1 {
		t.Fatalf("%d pictures from %.3f, sound from %.3f; want %d from 0", len(v), v[0], a[0], frames)
	}
	for _, s := range [][]float64{v, a} {
		for i := 1; i < len(s); i++ {
			if d := s[i] - s[i-1]; d <= 0 || d > .15 {
				t.Fatalf("a step of %.3f s at %.3f", d, s[i])
			}
		}
	}
	if d := v[len(v)-1] - a[len(a)-1]; math.Abs(d) > .2 {
		t.Fatalf("picture and sound end %.3f s apart", d)
	}
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("doesn't decode: %v %s", err, out)
	}
}

func TestConvertTranscode_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	c, _ := newConverter(t, f)
	j, st := want(t, c, f, 1500)
	if st.State != "waiting" || st.Size == 0 {
		t.Fatalf("status = %+v", st)
	}
	if err := c.make(j, f); err != nil {
		t.Fatal(err)
	}
	checkCopy(t, c.path(j, copyFile), "h264", 960)
	left, _ := filepath.Glob(filepath.Join(c.Dir, j.name(), "*"))
	if len(left) != 2 {
		t.Fatalf("left behind: %v", left)
	}
}

// An interrupted conversion goes on with the segments it has.
func TestConvertGoesOn_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	c, busy := newConverter(t, f)
	cfg := c.St.Config()
	cfg.X264Preset, cfg.TranscodeThreads = "veryslow", 1 // so that there is time to stop it
	c.St.SaveConfig(cfg)
	j, _ := want(t, c, f, 1500)
	dir := filepath.Join(c.Dir, j.name())
	go func() {
		for i := 0; i < 2000; i++ {
			if got, _ := filepath.Glob(filepath.Join(dir, "run-*", "2.ts")); len(got) > 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		busy.Store(true)
	}()
	if err := c.make(j, f); !errors.Is(err, proc.ErrYielded) {
		t.Fatalf("err = %v, want it to make way for playback", err)
	}
	if _, st := want(t, c, f, 1500); st.Reason != "playing" {
		t.Fatalf("status = %+v", st)
	}
	made, _ := filepath.Glob(filepath.Join(dir, "run-*", "*.ts"))
	busy.Store(false)
	runs := 0
	c.Busy = func() bool { // also asked while it works
		again, _ := filepath.Glob(filepath.Join(dir, "run-*", "0.ts"))
		runs = max(runs, len(again))
		return false
	}
	if err := c.make(j, f); err != nil {
		t.Fatal(err)
	}
	if runs != 1 || len(made) < 2 {
		t.Errorf("it began again: %d runs made the first segment; the first one made %v", runs, made)
	}
	checkCopy(t, c.path(j, copyFile), "h264", 960)
}

func TestConvertKeepsThePicture_FFmpeg(t *testing.T) {
	f := dolbyTestFile(t, "ac3", "ac-3")
	frames := len(packetTimes(t, f.Path, "v:0"))
	c, _ := newConverter(t, f)
	j, _ := want(t, c, f, 0)
	if err := c.make(j, f); err != nil {
		t.Fatal(err)
	}
	checkCopy(t, c.path(j, copyFile), "hevc", frames)
}

func TestConvertFails_FFmpeg(t *testing.T) {
	fftest.Need(t)
	f := hlsTestFile(t)
	c, _ := newConverter(t, f)
	f.Path = filepath.Join(t.TempDir(), "gone.mkv")
	j, _ := want(t, c, f, 1500)
	if err := c.make(j, f); err == nil || errors.Is(err, proc.ErrYielded) {
		t.Fatalf("err = %v, want a failure", err)
	}
}

func plainFile() *store.File {
	return &store.File{ID: 1, Path: "a.mkv", Mtime: 5, Info: &store.MediaInfo{Duration: 1000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "h264", Height: 1080, Bitrate: 9_000_000}, {Index: 1, Type: "audio", Codec: "dts"}}}}
}

func TestConvertWaits(t *testing.T) {
	f := plainFile()
	c, busy := newConverter(t, f)
	why := func() string {
		_, st := want(t, c, f, 1500)
		if st.State != "waiting" {
			t.Fatalf("status = %+v", st)
		}
		return st.Reason
	}
	busy.Store(true)
	if got := why(); got != "playing" {
		t.Errorf("while something plays: %q", got)
	}
	busy.Store(false)
	at := func(h int) string { return time.Now().Add(time.Duration(h) * time.Hour).Format("15:04") }
	c.Gate = &quiet.Gate{Settings: func() quiet.Settings { return quiet.Settings{Enabled: true, Start: at(2), End: at(4)} }}
	if _, st := want(t, c, f, 1500); st.Reason != "quiet" || st.From <= time.Now().Unix() {
		t.Errorf("before quiet hours: %+v", st)
	}
	c.Gate = &quiet.Gate{Overloaded: func(string) bool { return true }}
	if got := why(); got != "load" {
		t.Errorf("under load: %q", got)
	}
	c.Gate = nil
	c.Free = func() (int64, bool) { return spareSpace + 1000, true }
	if got := why(); got != "space" {
		t.Errorf("on a full disk: %q", got)
	}
	c.Free = nil
	if _, st := want(t, c, f, 3000); st.Reason != "queue" {
		t.Errorf("second in the queue: %+v", st)
	}
}

// Finished copies nobody fetched stop more from being made for that person,
// but not for someone else.
func TestConvertWaitsForThePhone(t *testing.T) {
	f := plainFile()
	c, _ := newConverter(t, f)
	for _, kbps := range []int{1000, 2000, 3000} {
		j, _ := want(t, c, f, kbps)
		j.ready = true
	}
	j, st := want(t, c, f, 4000)
	if st.Reason != "fetch" || c.next() != nil {
		t.Fatalf("status = %+v", st)
	}
	if _, err := c.Want(f, 4000, 1, 8); err != nil || c.next() != j {
		t.Fatal("it waits for someone else's phone")
	}
	c.Done(f, 4000, 1, 8)
	c.Done(f, 1000, 1, 7)
	if c.next() != j {
		t.Fatal("it still waits after one was fetched")
	}
}

func TestConvertRestartAndExpiry(t *testing.T) {
	f := plainFile()
	c, _ := newConverter(t, f)
	j, _ := want(t, c, f, 1500)
	done, _ := want(t, c, f, 2000)
	os.WriteFile(c.path(done, copyFile), []byte("x"), 0o644)
	old, _ := want(t, c, f, 3000)
	old.Users[7] = time.Now().Add(-keepCopy - time.Hour).Unix()
	c.save(old)
	os.MkdirAll(filepath.Join(c.Dir, "1-5.9.9"), 0o755) // no job file
	again := &Converter{St: c.St, Log: c.Log, Dir: c.Dir}
	again.load()
	again.expire()
	left, _ := os.ReadDir(c.Dir)
	if len(left) != 2 || len(again.jobs) != 2 || again.jobs[done.name()] == nil || !again.jobs[done.name()].ready ||
		again.jobs[j.name()] == nil || again.jobs[j.name()].ready {
		t.Fatalf("left: %v, jobs %v", left, again.jobs)
	}
}

// Dropping a copy ends the work on that one only, also while it waits for
// the disk.
func TestConvertDropEndsOnlyItsOwnRun(t *testing.T) {
	f := plainFile()
	c, _ := newConverter(t, f)
	release, err := proc.AcquireDisk(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := want(t, c, f, 1000)
	a.ready = true
	b, _ := want(t, c, f, 2000)
	done := make(chan error, 1)
	go func() { done <- c.make(b, f) }()
	for working := false; !working; time.Sleep(time.Millisecond) {
		c.mu.Lock()
		working = c.job == b
		c.mu.Unlock()
	}
	c.Done(f, 1000, 1, 7)
	select {
	case err := <-done:
		t.Fatalf("dropping another copy ended it: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	c.Done(f, 2000, 1, 7)
	select {
	case err := <-done:
		if !errors.Is(err, proc.ErrYielded) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on with a copy nobody wants")
	}
	release()
}

// A failed copy is tried again once someone has dropped it.
func TestConvertTriesAgain(t *testing.T) {
	f := plainFile()
	c, _ := newConverter(t, f)
	j, _ := want(t, c, f, 1000)
	c.Want(f, 1000, 1, 8)
	j.failed = true
	if _, st := want(t, c, f, 1000); st.State != "failed" {
		t.Fatalf("status = %+v", st)
	}
	c.Done(f, 1000, 1, 7)
	if again, st := want(t, c, f, 1000); again == j || st.State != "waiting" {
		t.Fatalf("status = %+v", st)
	}
}

func TestConvertForget(t *testing.T) {
	f := plainFile()
	c, _ := newConverter(t, f)
	want(t, c, f, 1500)
	c.Forget(f.ID)
	if left, _ := os.ReadDir(c.Dir); len(left) != 0 || len(c.jobs) != 0 {
		t.Fatalf("left: %v", left)
	}
}

func TestViewerTakesSlotFromConversion(t *testing.T) {
	s := &Transcodes{}
	ended := false
	if !s.AcquireBackground("offline:1", 1, func() { ended = true }) || s.Busy("x", 1) {
		t.Fatal("the background job should count as free")
	}
	if s.AcquireBackground("offline:2", 1, func() {}) || ended {
		t.Fatal("background work took another's slot")
	}
	if !s.Acquire("viewer", 1) || !ended {
		t.Fatal("the viewer didn't get the slot")
	}
	if s.Acquire("viewer 2", 1) {
		t.Fatal("over the limit")
	}
}

func TestCopyOverLimit(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.RemoteMaxBitrate = 4000
	info := plainFile().Info
	for _, x := range []struct {
		kbps   int
		remote bool
		want   bool
	}{{0, true, true}, {0, false, false}, {4000, true, false}, {8000, true, true}, {8000, false, false}} {
		if got := CopyOverLimit(cfg, info, x.kbps, x.remote); got != x.want {
			t.Errorf("%+v: %v", x, got)
		}
	}
}
