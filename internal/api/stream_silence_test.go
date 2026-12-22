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
	_, get := streamServerQuery(t, ffmpeg, file, duration, "h264")
	return func(at string) *httptest.ResponseRecorder { return get("vc=1&ac=1&a=1&sid=s1&t=" + at) }
}

func streamServerQuery(t *testing.T, ffmpeg, file string, duration float64, video string) (*Server, func(query string) *httptest.ResponseRecorder) {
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
		{Index: 0, Type: "video", Codec: video, Width: 320, Height: 180, Default: true},
		{Index: 1, Type: "audio", Codec: "eac3", Channels: 1, SampleRate: 48000, Default: true},
	}}, ""); err != nil {
		t.Fatal(err)
	}
	return s, func(query string) *httptest.ResponseRecorder {
		return adminRequest(t, h, token, "GET", "/api/files/"+strconv.FormatInt(id, 10)+"/stream?"+query, "")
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

// The Pi's encoder goes through MPEG-TS, and its second stage gives up when
// that has no audio, which a complete file's credits can lack too. Only
// that is retried with silence: a failed encoder or decoder is still
// reported, or retried, as before.
func TestHardwareEncodePastTheEndOfTheAudio(t *testing.T) {
	const head = `printf '\000\000\000\020ftypiso5\000\000\002\000\000\000\000\014moov1234'`
	for _, tc := range []struct {
		name           string
		stage1, stage2 string // shell; stage 2 only runs with video to read
		code           int
		runs           []string // each run's "hw" decoding and "silence"
	}{
		{"no audio", "echo video", `case "$*" in *anullsrc*) ` + head + `;; *) echo 'sample rate not set' >&2; exit 234;; esac`, 200, []string{"hw", "hw silence"}},
		{"hardware decoding fails too", `case "$*" in *hwaccel*) echo 'Failed to get HW surface' >&2; exit 1;; *) echo video;; esac`,
			`case "$*" in *anullsrc*) ` + head + `;; *) echo 'sample rate not set' >&2; exit 234;; esac`, 200, []string{"hw", "", "silence"}},
		{"the encoder fails", "echo 'Could not find a valid device' >&2; exit 1", head, 500, []string{"hw", ""}},
		{"silence doesn't help", "echo video", "echo 'sample rate not set' >&2; exit 234", 500, []string{"hw", "hw silence", "silence"}},
		{"audio", "echo video", head, 200, []string{"hw"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			calls, ffmpeg, movie := filepath.Join(dir, "calls"), filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "movie.mkv")
			// Stage 1 logs the run; stage 2 (which reads pipe:0) has the silence.
			script := "#!/bin/sh\ncase \"$*\" in\n*pipe:0*)\n  case \"$*\" in *anullsrc*) echo silence >> '" + calls + "';; esac\n" +
				"  if [ -z \"$(cat)\" ]; then echo 'Invalid data found when processing input' >&2; exit 183; fi\n  " + tc.stage2 + ";;\n" +
				"*)\n  case \"$*\" in *hwaccel*) echo run hw >> '" + calls + "';; *) echo run >> '" + calls + "';; esac\n  " + tc.stage1 + ";;\nesac\n"
			if err := os.WriteFile(ffmpeg, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(movie, []byte("x"), 0o600)
			s, get := streamServerQuery(t, ffmpeg, movie, 30, "hevc")
			cfg := s.St.Config()
			cfg.VideoEncoder, cfg.HWDecode = "h264_v4l2m2m", true
			if _, err := s.St.SaveConfig(cfg); err != nil {
				t.Fatal(err)
			}
			s.FF.V4L2Device, s.FF.HEVCHWDecode = true, true
			w := get("vc=0&ac=0&a=1&sid=s1&t=12")
			b, _ := os.ReadFile(calls)
			// The stages start together: their order within a run varies.
			var runs []string
			silences := 0
			for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				if l == "silence" {
					silences++
				} else {
					runs = append(runs, strings.TrimSpace(strings.TrimPrefix(l, "run")))
				}
			}
			var want []string
			wantSilences := 0
			for _, r := range tc.runs {
				if strings.HasSuffix(r, "silence") {
					wantSilences++
				}
				want = append(want, strings.TrimSpace(strings.TrimSuffix(r, "silence")))
			}
			if w.Code != tc.code || strings.Join(runs, ",") != strings.Join(want, ",") || silences != wantSilences {
				t.Fatalf("status %d, runs %q with %d of silence; want %d, %q with %d", w.Code, runs, silences, tc.code, want, wantSilences)
			}
			if got := w.Header().Get("X-Lex-Silence") != ""; got != (tc.code == 200 && wantSilences > 0) {
				t.Errorf("X-Lex-Silence set: %v", got)
			}
		})
	}
}
