package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func needFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
}

// liveTS writes secs of H.264 (a keyframe a second) and AAC as MPEG-TS.
func liveTS(t *testing.T, path string, secs int) []byte {
	t.Helper()
	d := strconv.Itoa(secs)
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d="+d, "-f", "lavfi", "-i", "sine=d="+d,
		"-c:v", "libx264", "-g", "25", "-bf", "2", "-c:a", "aac", "-f", "mpegts", path).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// probePackets lists the first video packets of a file: pts and keyframe flag.
func probePackets(t *testing.T, path string, n int) (pts []float64, key []bool) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0",
		"-read_intervals", "%+#"+strconv.Itoa(n), path).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Fields(string(out)) {
		f := strings.Split(line, ",")
		v, _ := strconv.ParseFloat(f[0], 64)
		pts = append(pts, v)
		key = append(key, len(f) > 1 && strings.HasPrefix(f[1], "K"))
	}
	return pts, key
}

// The restream finds the PAT, PMT and video keyframes in ffmpeg's MPEG-TS,
// and a joiner's copy starts with them and a keyframe.
func TestRestreamJoinsAtPlayhead(t *testing.T) {
	needFFmpeg(t)
	dir := t.TempDir()
	ts := liveTS(t, filepath.Join(dir, "a.ts"), 5) // keyframes every second
	rs := &restream{ready: make(chan struct{}), viewers: map[*restreamViewer]bool{}}
	// Fed in odd pieces of whole packets, as from a pipe, and all at once,
	// as the ingest reads a live HLS channel's first segments.
	half := len(ts) / tsPacket / 2 * tsPacket
	rs.feed(ts[:half])
	rs.feed(ts[half:])
	if rs.pmtPID == 0 || rs.videoPID == 0 || len(rs.pat) != tsPacket || len(rs.pmt) != tsPacket || len(rs.segs) < 4 {
		t.Fatalf("pmt %d video %d segments %d", rs.pmtPID, rs.videoPID, len(rs.segs))
	}
	for _, sg := range rs.segs {
		if first := sg.data[:tsPacket]; tsPID(first) != rs.videoPID || !tsKeyframe(first) || sg.pts < 0 {
			t.Fatal("a kept segment doesn't start at a keyframe with a timestamp")
		}
	}
	joinedAt := func() (pts []float64, key []bool) {
		t.Helper()
		head := <-rs.join().ch
		if !bytes.Equal(head[:tsPacket], rs.pat) || !bytes.Equal(head[tsPacket:2*tsPacket], rs.pmt) {
			t.Fatal("joiner's copy doesn't start with the PAT and PMT")
		}
		joined := filepath.Join(dir, "joined.ts")
		if err := os.WriteFile(joined, head, 0o600); err != nil {
			t.Fatal(err)
		}
		pts, key = probePackets(t, joined, 3)
		if len(key) == 0 || !key[0] {
			t.Fatalf("joiner's first video packets: pts %v key %v", pts, key)
		}
		return pts, key
	}
	pts, _ := joinedAt()
	first := pts[0]
	if got := float64(rs.segs[0].pts) / 90000; got < first-0.001 || got > first+0.001 {
		t.Fatalf("keyframe PTS read as %v, ffprobe says %v", got, first)
	}
	// A viewer who tuned in with the channel has played 2.5s since: a
	// joiner starts at the keyframe before that, and no earlier is kept.
	// (Joining before any more stream comes, and so before old segments go.)
	rs.anchorAt = rs.anchorAt.Add(-2500 * time.Millisecond)
	if pts, _ = joinedAt(); pts[0]-first < 1.9 || pts[0]-first > 2.1 {
		t.Fatalf("joined %vs after the first keyframe, want 2", pts[0]-first)
	}
	rs.feed(nil)
	if float64(rs.segs[0].pts)/90000-first < 1.9 {
		t.Fatalf("kept %d segments from %vs", len(rs.segs), float64(rs.segs[0].pts)/90000-first)
	}
	// Timestamps jumping back (a new programme) start the playhead again.
	rs.feed(ts[:half])
	if pts, _ = joinedAt(); pts[0] != first {
		t.Fatalf("after the jump joined at %v, want %v", pts[0], first)
	}
	// Radio: a PMT without video is still a PMT.
	if _, ok := pmtVideo(rs.pat); ok {
		t.Fatal("PAT read as a PMT")
	}
}

func TestTSPTS(t *testing.T) {
	for _, pts := range []int64{0, 133200, 1<<33 - 1, 0x1_2345_6789, 0x0_aaaa_5555} {
		p := make([]byte, tsPacket)
		p[0], p[1], p[3] = 0x47, 0x40, 0x10 // payload starts here, no adaptation field
		pes := p[4:]
		copy(pes, []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0x80, 5})
		pes[9] = 0x21 | byte(pts>>29&0x0e)
		pes[10] = byte(pts >> 22)
		pes[11] = byte(pts>>14) | 1
		pes[12] = byte(pts >> 7)
		pes[13] = byte(pts<<1) | 1
		if got := tsPTS(p); got != pts {
			t.Errorf("PTS %#x read as %#x", pts, got)
		}
		pes[7] = 0 // no PTS
		if got := tsPTS(p); got != -1 {
			t.Errorf("no PTS read as %#x", got)
		}
	}
}

// A viewer that stops reading is dropped rather than holding up the rest.
func TestRestreamDropsStalledViewer(t *testing.T) {
	defer func(n int) { viewerQueueLimit = n }(viewerQueueLimit)
	viewerQueueLimit = 10 * tsPacket
	rs := &restream{ready: make(chan struct{}), viewers: map[*restreamViewer]bool{}}
	slow, quick := rs.join(), rs.join()
	pkt := make([]byte, 4*tsPacket)
	for i := range 3 {
		rs.feed(pkt)
		rs.took(quick, len(<-quick.ch))
		if i == 1 && rs.count() != 2 {
			t.Fatal("dropped too soon")
		}
	}
	if rs.count() != 1 || !rs.viewers[quick] {
		t.Fatalf("%d viewers", rs.count())
	}
	n := 0
	for range slow.ch {
		n++
	}
	if n != 2 {
		t.Fatalf("stalled viewer got %d pieces before its end", n)
	}
	rs.leave(slow) // gone already: no double close
}

// Two viewers of a channel share one fetch; the one who tunes in later
// gets an MP4 that starts at 0 with a keyframe. When the last viewer
// leaves, the fetch stops after the grace period.
func TestRestreamSharesOneFetch(t *testing.T) {
	needFFmpeg(t)
	defer func(d time.Duration) { restreamGrace = d }(restreamGrace)
	restreamGrace = 300 * time.Millisecond
	dir := t.TempDir()
	ts := liveTS(t, filepath.Join(dir, "a.ts"), 8)
	var fetches, open atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		open.Add(1)
		defer open.Add(-1)
		w.Header().Set("Content-Type", "video/mp2t")
		// Like a live HLS channel: the last few seconds at once, then real
		// time (8 seconds of stream in all).
		step := len(ts) / 80 / tsPacket * tsPacket
		burst := 30 * step
		if _, err := w.Write(ts[:burst]); err != nil {
			return
		}
		for i := burst; i < len(ts); i += step {
			if _, err := w.Write(ts[i:min(i+step, len(ts))]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-time.After(100 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	}))
	defer origin.Close()

	s, h := securityServer(t)
	s.FF.Path, s.FF.Probe = "ffmpeg", "ffprobe"
	viewer := tvLibrary(t, s)
	admin, _ := s.St.CreateUser("boss", "test-password-123", true)
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	w := adminRequest(t, h, token, "POST", "/api/admin/tv/streams", `[{"name":"News","url":"`+origin.URL+`/live.ts"}]`)
	var l tvLineup
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	watch := func(ctx context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://lex.test/api/tv/"+l.Saved+"/stream", nil).WithContext(ctx)
		r.AddCookie(&http.Cookie{Name: "lex_token", Value: viewer})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	var wg sync.WaitGroup
	var first, second *httptest.ResponseRecorder
	wg.Add(2)
	go func() { defer wg.Done(); first = watch(context.Background()) }()
	// Once the first viewer is watching, a second tunes in a second later.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		liveSends.Lock()
		n := len(liveSends.m)
		liveSends.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first viewer never started")
		}
	}
	time.Sleep(time.Second)
	before := fetches.Load() // adding the channel and the first tune probe it
	// The second viewer leaves after two seconds.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { defer wg.Done(); second = watch(ctx) }()
	wg.Wait()

	if got := fetches.Load() - before; got != 0 {
		t.Fatalf("the second viewer fetched the channel again (%d more fetches)", got)
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{"first": first, "second": second} {
		body := rec.Body.Bytes()
		if rec.Code != 200 || len(body) < 1000 || string(body[4:8]) != "ftyp" {
			t.Fatalf("%s viewer: %d, %d bytes", name, rec.Code, len(body))
		}
		mp4 := filepath.Join(dir, name+".mp4")
		if err := os.WriteFile(mp4, body, 0o600); err != nil {
			t.Fatal(err)
		}
		pts, key := probePackets(t, mp4, 4)
		if len(pts) == 0 || !key[0] || pts[0] > 0.5 {
			t.Fatalf("%s viewer's MP4 starts at %v (keyframe %v)", name, pts, key)
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", mp4).Output()
		if err != nil || !strings.Contains(string(out), "h264") || !strings.Contains(string(out), "aac") {
			t.Fatalf("%s viewer got %q, %v", name, out, err)
		}
	}
	if len(second.Body.Bytes()) >= len(first.Body.Bytes()) {
		t.Fatalf("the second viewer got %d bytes, the first %d", second.Body.Len(), first.Body.Len())
	}

	// Watching until the channel ended: no fetch left running.
	s.live.mu.Lock()
	left := len(s.live.m)
	s.live.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d restreams left", left)
	}

	// One viewer who leaves early: the fetch goes on for the grace period,
	// then stops.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel2()
	if rec := watch(ctx2); rec.Code != 200 {
		t.Fatalf("third viewer: %d", rec.Code)
	}
	if open.Load() != 1 {
		t.Fatal("the fetch stopped with no grace")
	}
	deadline := time.Now().Add(3 * time.Second)
	for open.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if open.Load() != 0 {
		t.Fatal("the fetch went on after the grace period")
	}
}
