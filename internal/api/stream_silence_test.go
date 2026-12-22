package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lex/internal/cache"
	"lex/internal/store"
	"lex/internal/stream"
)

// streamServer serves file as a movie with E-AC-3 audio and returns a
// function that requests its remux from t seconds in.
func streamServer(t *testing.T, ffmpeg, file string, duration float64) func(at string) *httptest.ResponseRecorder {
	t.Helper()
	s, h := securityServer(t)
	s.Sess = stream.NewManager(s.St, s.Log)
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	s.FF.Path = ffmpeg
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	lib, _ := s.St.CreateLibrary("Movies", "movies", []string{filepath.Dir(file)})
	itemID, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Movie", Path: file})
	id, err := s.St.InsertFile(&store.File{ItemID: itemID, LibraryID: lib.ID, Path: file, Size: 1, Mtime: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.St.SaveProbe(id, &store.MediaInfo{Duration: duration, Bitrate: 1_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 320, Height: 180, Default: true},
		{Index: 1, Type: "audio", Codec: "eac3", Channels: 1, SampleRate: 48000, Default: true},
	}}, ""); err != nil {
		t.Fatal(err)
	}
	return func(at string) *httptest.ResponseRecorder {
		return adminRequest(t, h, token, "GET", "/api/files/"+strconv.FormatInt(id, 10)+"/stream?vc=1&ac=1&a=1&sid=s1&t="+at, "")
	}
}

// A cut-off MKV has no index to find an earlier audio packet with, so from
// past the end of its (E-)AC-3 track ffmpeg writes a moov without a size
// and exits 0 (#384). The picture is served with silence instead.
func TestStreamPastTheEndOfDolbyAudio(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	dir := t.TempDir()
	full, cut := filepath.Join(dir, "full.mkv"), filepath.Join(dir, "cut.mkv")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=30", "-f", "lavfi", "-i", "sine=d=5:sample_rate=48000",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "48", "-c:a", "eac3", full).CombinedOutput(); err != nil {
		t.Fatalf("make fixture: %v %s", err, out)
	}
	b, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cut, b[:len(b)*3/4], 0o600); err != nil {
		t.Fatal(err)
	}
	get := streamServer(t, "ffmpeg", cut, 30)
	for _, tc := range []struct {
		at     string
		silent bool
	}{{"2", false}, {"12", true}} {
		w := get(tc.at)
		if w.Code != 200 {
			t.Fatalf("from %s s: %d %s", tc.at, w.Code, w.Body)
		}
		mp4 := filepath.Join(dir, tc.at+".mp4")
		os.WriteFile(mp4, w.Body.Bytes(), 0o600)
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,nb_read_packets,start_time", "-count_packets", "-of", "json", mp4).Output()
		if err != nil {
			t.Fatalf("from %s s: %v", tc.at, err)
		}
		var probe struct {
			Streams []struct {
				Codec   string `json:"codec_name"`
				Packets string `json:"nb_read_packets"`
				Start   string `json:"start_time"`
			}
		}
		if err := json.Unmarshal(out, &probe); err != nil || len(probe.Streams) != 2 {
			t.Fatalf("from %s s: %v %s", tc.at, err, out)
		}
		v, a := probe.Streams[0], probe.Streams[1]
		if n, _ := strconv.Atoi(v.Packets); v.Codec != "h264" || n < 100 {
			t.Errorf("from %s s: picture %+v", tc.at, v)
		}
		packets, _ := strconv.Atoi(a.Packets)
		if a.Codec != "eac3" || packets == 0 || (packets == 16) != tc.silent {
			t.Errorf("from %s s: audio %+v, silent %v", tc.at, a, tc.silent)
		}
		if start, _ := strconv.ParseFloat(a.Start, 64); tc.silent && (start < 11.9 || start > 12.1) {
			t.Errorf("silence starts at %s, not at the seek", a.Start)
		}
	}
}

// When silence doesn't help either, the player gets an error it can act on,
// not a 200 with an MP4 nothing can parse.
func TestStreamReportsAnUnusableMP4(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	ffmpeg := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\necho \"$*\" >> '" + calls + "'\nprintf '\\000\\000\\000\\020ftypiso5\\000\\000\\002\\000\\000\\000\\000\\000moov1234'\n"
	if err := os.WriteFile(ffmpeg, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	movie := filepath.Join(dir, "movie.mkv")
	os.WriteFile(movie, []byte("x"), 0o600)
	w := streamServer(t, ffmpeg, movie, 30)("12")
	if w.Code != 500 {
		t.Fatalf("status %d %q", w.Code, w.Body)
	}
	b, _ := os.ReadFile(calls)
	if runs := strings.Split(strings.TrimSpace(string(b)), "\n"); len(runs) != 2 || strings.Contains(runs[0], "anullsrc") || !strings.Contains(runs[1], "anullsrc") {
		t.Fatalf("ffmpeg runs: %q", runs)
	}
}
