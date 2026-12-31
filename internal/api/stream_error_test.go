package api

import (
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"lex/internal/fftest"
	"lex/internal/store"
)

func TestStreamErrorHidesAddress(t *testing.T) {
	st := store.TVStream{URL: "http://tv.test/live/me/my pass/1.m3u8"}
	for in, want := range map[string]string{
		"first\n" + st.URL + ": Server returned 403 Forbidden (access denied)":  "Server returned 403 Forbidden (access denied)",
		"https://cdn.test/me/pass/1.ts: Connection refused":                     "Connection refused",
		"[hls @ 0x1] Error when loading first segment 'http://a.test/u/p/1.ts'": "[hls @ 0x1] Error when loading first segment '(address hidden)",
		"Failed to open crypto+HTTP://a.test/u/p/1.ts now":                      "Failed to open (address hidden) now",
		"Invalid data found when processing input":                              "Invalid data found when processing input",
		"": "",
	} {
		if got := streamError(in, st); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

// Neither viewers nor the log get the address of a channel that won't open.
func TestStreamAddressStaysPrivate_FFmpeg(t *testing.T) {
	fftest.Need(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 403) }))
	defer origin.Close()
	s, h := securityServer(t)
	s.FF.Path, s.FF.Probe = "ffmpeg", "ffprobe"
	viewer := tvLibrary(t, s)
	st := store.TVStream{ID: "a", Name: "News", URL: origin.URL + "/live/myuser/SECRETPASS/1.m3u8"}
	if _, err := s.St.UpdateConfig(func(c *store.Config) error { c.TVStreams = []store.TVStream{st}; return nil }); err != nil {
		t.Fatal(err)
	}
	check := func(what string, code int, body string) {
		t.Helper()
		if code != 502 || !strings.Contains(body, "403") {
			t.Errorf("%s: %d %s", what, code, body)
		}
		if strings.Contains(body, "SECRETPASS") || strings.Contains(body, "myuser") {
			t.Errorf("%s shows the address: %s", what, body)
		}
	}
	get := func(path string) (int, string) {
		w := adminRequest(t, h, viewer, "GET", path, "")
		return w.Code, w.Body.String()
	}
	for _, path := range []string{"/api/tv/stream-a/stream", "/api/tv/stream-a/stream/info"} {
		code, body := get(path)
		check(path, code, body)
	}
	// With a probe from when it still worked, the fetch is what fails.
	rs, v, _, err := s.joinRestream("stream-a", st, streamProbe{Program: -1, Video: "h264"})
	if err != nil {
		t.Fatal(err)
	}
	defer rs.leave(v)
	<-rs.ready
	check("fetch", 502, rs.err.Error())
}

// ffmpeg's reason for failing can come after its output has closed.
func TestStreamErrorAfterOutputCloses(t *testing.T) {
	s, _ := securityServer(t)
	s.FF.Path = filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\nexec 1>&-\nsleep 0.3\necho 'Server returned 403 Forbidden (access denied)' >&2\nexit 1\n"
	if err := os.WriteFile(s.FF.Path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	st := store.TVStream{ID: "a", Name: "News", URL: "http://tv.test/live.m3u8"}
	rs, v, _, err := s.joinRestream("stream-a", st, streamProbe{Program: -1, Video: "h264"})
	if err != nil {
		t.Fatal(err)
	}
	defer rs.leave(v)
	<-rs.ready
	if rs.err == nil || !strings.Contains(rs.err.Error(), "403") {
		t.Fatalf("err = %v, want the 403", rs.err)
	}
}

func TestParallelLoginsAreLimited(t *testing.T) {
	s, h := securityServer(t)
	if _, err := s.St.CreateInitialAdmin("admin", "test-password-123"); err != nil {
		t.Fatal(err)
	}
	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			r := httptest.NewRequest("POST", "http://lex.test/api/auth/login", strings.NewReader(`{"name":"admin","password":"wrong-guess"}`))
			r.RemoteAddr = "192.0.2.1:1"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code == 401 {
				checked.Add(1)
			}
		})
	}
	wg.Wait()
	if n := checked.Load(); n != loginLimit {
		t.Fatalf("%d guesses were checked, want %d", n, loginLimit)
	}
}

func TestUnencodableAnswerIsAnError(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]float64{"a": math.NaN()})
	if w.Code != 500 || !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
}
