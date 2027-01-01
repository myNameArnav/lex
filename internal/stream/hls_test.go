package stream

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lex/internal/fftest"
	"lex/internal/logx"
	"lex/internal/store"
)

// hlsTestFile makes a 40 s MKV (H.264 + AAC) whose keyframes are every
// 2.5 s, so copied segments can't be 6 s long. Like most films it has
// B-frames, so its first decode time is before its first picture.
func hlsTestFile(t *testing.T) *store.File {
	t.Helper()
	fftest.Need(t)
	path := filepath.Join(t.TempDir(), "clip.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=40",
		"-f", "lavfi", "-i", "sine=f=440:d=40", "-c:v", "libx264", "-preset", "ultrafast", "-g", "60", "-keyint_min", "60",
		"-sc_threshold", "0", "-bf", "3", "-b_strategy", "0", "-c:a", "aac", "-shortest", path).CombinedOutput()
	if err != nil {
		t.Fatalf("can't make test clip: %v %s", err, out)
	}
	st, _ := os.Stat(path)
	return &store.File{ID: 1, Path: path, Mtime: st.ModTime().Unix(), Size: st.Size(), Info: &store.MediaInfo{
		Duration: 40, Streams: []store.Stream{
			{Index: 0, Type: "video", Codec: "h264", Width: 320, Height: 180, CodecString: "avc1.64000d"},
			{Index: 1, Type: "audio", Codec: "aac", Channels: 1, CodecString: "mp4a.40.2"},
		}}}
}

// hevcTestFile is the same with HEVC, whose copied segments are fMP4. It's a
// small gray clip made beforehand with x265, which Lex's FFmpeg doesn't have.
func hevcTestFile(t *testing.T) *store.File {
	t.Helper()
	f := *hlsTestFile(t)
	info := *f.Info
	info.Streams = slices.Clone(info.Streams)
	info.Streams[0].Codec, info.Streams[0].CodecString = "hevc", "hvc1.1.6.L30.90"
	f.Path, f.Info = filepath.Join("testdata", "hevc.mkv"), &info
	return &f
}

// dolbyTestFile is hevcTestFile with its sound in AC-3 or E-AC-3.
func dolbyTestFile(t *testing.T, codec, codecString string) *store.File {
	t.Helper()
	f := *hevcTestFile(t)
	path := filepath.Join(t.TempDir(), codec+".mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-i", f.Path, "-map", "0", "-c:v", "copy", "-c:a", codec, "-b:a", "96k", path).CombinedOutput()
	if err != nil {
		t.Fatalf("can't make test clip: %v %s", err, out)
	}
	info := *f.Info
	info.Streams = slices.Clone(info.Streams)
	info.Streams[1].Codec, info.Streams[1].CodecString = codec, codecString
	f.Path, f.Info = path, &info
	return &f
}

// packetTimes returns the presentation times of a stream's packets in a
// segment, sorted.
func packetTimes(t *testing.T, path, stream string) []float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", stream, "-show_entries", "packet=pts_time",
		"-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	var times []float64
	for _, l := range strings.Fields(string(out)) {
		v, err := strconv.ParseFloat(strings.TrimSuffix(l, ","), 64)
		if err != nil {
			t.Fatalf("ffprobe %s: %v", path, err)
		}
		times = append(times, v)
	}
	if len(times) == 0 {
		t.Fatalf("no %s packets in %s", stream, path)
	}
	slices.Sort(times)
	return times
}

// tsCounters returns the first and last continuity counter of each PID.
func tsCounters(t *testing.T, path string) (first, last map[int]byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || len(b)%188 != 0 {
		t.Fatalf("%s: %d bytes, %v", path, len(b), err)
	}
	first, last = map[int]byte{}, map[int]byte{}
	for ; len(b) > 0; b = b[188:] {
		if b[3]&0x10 == 0 { // no payload: the counter doesn't move
			continue
		}
		pid, n := int(b[1]&0x1f)<<8|int(b[2]), b[3]&0xf
		if _, ok := first[pid]; !ok {
			first[pid] = n
		}
		last[pid] = n
	}
	return first, last
}

func newTestHLS(t *testing.T) *HLS {
	h := NewHLS(filepath.Join(t.TempDir(), "hls"), "ffmpeg", logx.New(50, false))
	t.Cleanup(func() {
		h.mu.Lock()
		for _, j := range h.jobs {
			h.dropLocked(j)
		}
		h.mu.Unlock()
	})
	return h
}

// Every segment holds exactly the pictures the playlist gives it, at
// hlsClock plus their time in the file, whichever ffmpeg run made it.
func TestHLSSegmentsMatchPlaylist_FFmpeg(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.VideoEncoder, cfg.X264Preset = "libx264", "veryfast" // ARM's default preset has no B-frames
	ff := FFInfo{Encoders: []string{"libx264"}}
	h264, hevc := hlsTestFile(t), hevcTestFile(t)
	for _, c := range []struct {
		name   string
		file   *store.File
		copy   bool
		ext    string
		bounds []float64
	}{
		// Keyframes every 2.5 s: copies are cut at 0, 7.5, 15, ...
		{"copy", h264, true, ".ts", []float64{0, 7.5, 15}},
		{"copy-hevc", hevc, true, ".m4s", []float64{0, 7.5, 15}},
		{"copy-hevc-ac3", dolbyTestFile(t, "ac3", "ac-3"), true, ".m4s", []float64{0, 7.5, 15}},
		{"copy-hevc-eac3", dolbyTestFile(t, "eac3", "ec-3"), true, ".m4s", []float64{0, 7.5, 15}},
		{"transcode", h264, false, ".ts", []float64{0, 6, 12}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, f, ctx := newTestHLS(t), c.file, context.Background()
			p := Params{FileID: 1, SessionID: "s", VideoCopy: c.copy, AudioCopy: true, Audio: 1, Burn: -1, Bitrate: 800, Height: 180, Channels: 2}
			if c.copy && !h.CanCopy(f) {
				t.Fatal("no keyframe index for an MKV")
			}
			b := h.bounds(f, p)
			if len(b) < 6 || !slices.Equal(b[:3], c.bounds) {
				t.Fatalf("boundaries = %v", b)
			}
			pl := h.Playlist(f, p, nil)
			if !strings.Contains(pl, "#EXTINF:") || !strings.HasSuffix(pl, "#EXT-X-ENDLIST\n") {
				t.Fatalf("bad playlist:\n%s", pl)
			}
			var init []byte
			segment := func(n int) string {
				t.Helper()
				path, err := h.Segment(ctx, cfg, ff, f, p, n, 0)
				if err != nil {
					t.Fatalf("segment %d: %v", n, err)
				}
				if filepath.Ext(path) != c.ext {
					t.Fatalf("segment %d is %s", n, path)
				}
				if c.ext == ".ts" {
					return path
				}
				// A player keeps the init segment it got first, so every
				// run has to make the same one.
				ip, err := h.Segment(ctx, cfg, ff, f, p, -1, 0)
				if err != nil {
					t.Fatalf("init segment: %v", err)
				}
				head, _ := os.ReadFile(ip)
				if init == nil {
					init = head
				} else if !bytes.Equal(init, head) {
					t.Errorf("the init segment changed at segment %d", n)
				}
				body, _ := os.ReadFile(path)
				whole := filepath.Join(t.TempDir(), "whole.mp4")
				if err := os.WriteFile(whole, slices.Concat(init, body), 0o644); err != nil {
					t.Fatal(err)
				}
				return whole
			}
			const frame = 1.0 / 24
			near := func(a, b float64) bool { return math.Abs(a-b) < 0.002 } // MKV times are in ms
			var prev string
			// In order from the start, then runs that start at segment 4, 0
			// and 1, as after a seek or for a segment deleted since.
			for i, n := range []int{0, 1, 2, 4, 0, 1} {
				if i > 2 {
					j := h.job(f, p)
					<-j.done
					os.Remove(j.raw(n))
					os.Remove(j.served(n))
				}
				path := segment(n)
				if start := h.job(f, p).start; i > 2 && start != n {
					t.Fatalf("segment %d came from the run that started at %d", n, start)
				}
				v := packetTimes(t, path, "v:0")
				first, last := v[0]-hlsClock, v[len(v)-1]-hlsClock
				if !near(first, b[n]) || !near(last, b[n+1]-frame) {
					t.Errorf("segment %d runs from %.3f to %.3f, playlist says %.3f to %.3f", n, first, last, b[n], b[n+1]-frame)
				}
				if want := int(math.Round((b[n+1] - b[n]) / frame)); len(v) != want {
					t.Errorf("segment %d has %d pictures, want %d", n, len(v), want)
				}
				if n == 0 {
					// The sound starts with the picture, but for AAC's priming.
					if a := packetTimes(t, path, "a:0")[0] - hlsClock; a < -0.05 || a > 0.002 {
						t.Errorf("sound starts at %.3f", a)
					}
				} else if i == 1 || i == 2 {
					// Same run as the segment before: the sound carries on
					// from it, and so do the TS packet counters.
					was, now := packetTimes(t, prev, "a:0"), packetTimes(t, path, "a:0")
					if gap, packet := now[0]-was[len(was)-1], was[1]-was[0]; math.Abs(gap-packet) > 0.008 {
						t.Errorf("segment %d's sound starts %.3f s after the last packet before it", n, gap)
					}
					if c.ext == ".ts" {
						_, end := tsCounters(t, prev)
						start, _ := tsCounters(t, path)
						for pid, n1 := range start {
							if want := (end[pid] + 1) & 0xf; n1 != want {
								t.Errorf("segment %d: PID %d's counter starts at %d, want %d", n, pid, n1, want)
							}
						}
					}
				}
				prev = path
			}
		})
	}
}

func TestHLSRestartsForDeletedSegment_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	cfg := store.DefaultConfig()
	h := newTestHLS(t)
	p := Params{FileID: 1, SessionID: "rewind", VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1}
	ctx := context.Background()
	for n := 0; n <= 3; n++ {
		if _, err := h.Segment(ctx, cfg, FFInfo{}, f, p, n, 0); err != nil {
			t.Fatal(err)
		}
	}
	// The janitor deletes segments well behind the player; seeking back to
	// one used to wait 90 s for a file that was never rewritten.
	j := h.job(f, p)
	os.Remove(j.raw(1))
	os.Remove(j.served(1))
	done := make(chan error, 1)
	go func() { _, err := h.Segment(ctx, cfg, FFInfo{}, f, p, 1, 0); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("rewinding to a deleted segment hung")
	}
}

func TestHLSTranscodeLimitIsShared_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	cfg := store.DefaultConfig()
	cfg.VideoEncoder = "libx264"
	cfg.MaxTranscodes = 1
	h := newTestHLS(t)
	// An MSE transcode already holds the only slot.
	if !h.Slots.Acquire("mse:other:1", 1) {
		t.Fatal("first slot refused")
	}
	p := Params{FileID: 1, SessionID: "second", AudioCopy: true, Audio: 1, Burn: -1, Bitrate: 800, Height: 180, Channels: 2}
	if _, err := h.Segment(context.Background(), cfg, FFInfo{Encoders: []string{"libx264"}}, f, p, 0, 0); !errors.Is(err, ErrLimit) {
		t.Fatalf("second transcode: err = %v, want ErrLimit", err)
	}
	h.Slots.Release("mse:other:1")
	if _, err := h.Segment(context.Background(), cfg, FFInfo{Encoders: []string{"libx264"}}, f, p, 0, 0); err != nil {
		t.Fatalf("after the slot was freed: %v", err)
	}
	h.Stop("second")
	deadline := time.Now().Add(10 * time.Second)
	for h.Slots.Count() != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := h.Slots.Count(); n != 0 {
		t.Fatalf("slot still held after Stop: %d", n)
	}
}

// Stopping takes the server's lock and then the job's, so starting, which
// has the job's, must never wait for the server's.
func TestHLSStartNeedsNoServerLock_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	h := newTestHLS(t)
	p := Params{FileID: 1, SessionID: "order", VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1}
	j := h.job(f, p)
	h.mu.Lock()
	started := make(chan error, 1)
	go func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		started <- h.startLocked(j, store.DefaultConfig(), FFInfo{}, f, p, 0, 0)
	}()
	var err error
	select {
	case err = <-started:
	case <-time.After(5 * time.Second):
		err = errors.New("starting waits for the server's lock")
	}
	h.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func TestHLSConcurrentRequestsAndStop_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	cfg := store.DefaultConfig()
	h := newTestHLS(t)
	p := Params{FileID: 1, SessionID: "busy", VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			h.Segment(ctx, cfg, FFInfo{}, f, p, n%4, 0)
		}(i)
	}
	time.Sleep(200 * time.Millisecond)
	h.Stop("busy")
	wg.Wait()
	// A stopped job can't be restarted by a late request.
	if _, err := h.Segment(context.Background(), cfg, FFInfo{}, f, p, 0, 0); err != nil {
		t.Fatalf("new request after Stop: %v", err)
	}
	if !validSID.MatchString("abc-123") || validSID.MatchString("") || validSID.MatchString("a|b") {
		t.Fatal("session id validation")
	}
}

// Count returns the number of running transcodes.
func (t *Transcodes) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.held)
}

// A file with an SSD copy is planned from the copy alone: the original's
// drive may be asleep. A drive that can't be read isn't remembered as a file
// without an index.
func TestCanCopyReadsCachedCopy_FFmpeg(t *testing.T) {
	clip := hlsTestFile(t)
	h := newTestHLS(t)
	f := *clip
	f.Path = filepath.Join(t.TempDir(), "unreachable", "film.mkv")
	if h.CanCopy(&f) {
		t.Fatal("an unreadable file has an index")
	}
	h.Resolve = func(*store.File) string { return clip.Path }
	if !h.CanCopy(&f) {
		t.Fatal("the copy's index wasn't used")
	}
	// Remembered, without keeping every film's times.
	h.kf = nil
	h.Resolve = func(*store.File) string { t.Error("file read again"); return clip.Path }
	if !h.CanCopy(&f) {
		t.Fatal("forgot that the file has an index")
	}
}
