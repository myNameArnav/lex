package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lex/internal/logx"
)

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Big subtitles go out gzipped from a copy made on the first request; range
// requests, clients without gzip and revalidations get what they asked for.
func TestServeCompressibleCachesGzip(t *testing.T) {
	data := t.TempDir()
	s := &Server{DataDir: data, Log: logx.New(10, false)}
	src := filepath.Join(data, "subs", "7-123-2.ass")
	os.MkdirAll(filepath.Dir(src), 0o755)
	body := []byte(strings.Repeat("Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Hello there\n", 2000))
	if err := os.WriteFile(src, body, 0o644); err != nil {
		t.Fatal(err)
	}
	h := s.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/x-ssa; charset=utf-8")
		s.serveCompressible(w, r, src)
	}))
	get := func(hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/files/7/subs/2.ass", nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	gz := map[string]string{"Accept-Encoding": "gzip, br"}

	for i := range 2 { // builds the copy, then serves it
		w := get(gz)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("request %d: %d, encoding %q", i, w.Code, w.Header().Get("Content-Encoding"))
		}
		if w.Body.Len() > len(body)/10 {
			t.Errorf("request %d: %d bytes gzipped of %d", i, w.Body.Len(), len(body))
		}
		if got := gunzip(t, w.Body.Bytes()); !bytes.Equal(got, body) {
			t.Fatalf("request %d: body differs after gunzip", i)
		}
	}
	copyPath := filepath.Join(data, "subs", "gz", "7-123-2.ass.gz")
	if _, err := os.Stat(copyPath); err != nil {
		t.Fatalf("no cached copy: %v", err)
	}

	if w := get(nil); w.Header().Get("Content-Encoding") != "" || !bytes.Equal(w.Body.Bytes(), body) {
		t.Errorf("no Accept-Encoding: encoding %q, %d bytes", w.Header().Get("Content-Encoding"), w.Body.Len())
	}
	if w := get(map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"}); w.Code != 206 || w.Header().Get("Content-Encoding") != "" || w.Body.String() != string(body[:10]) {
		t.Errorf("range: %d %q %q", w.Code, w.Header().Get("Content-Encoding"), w.Body.String())
	}
	st, _ := os.Stat(src)
	if w := get(map[string]string{"Accept-Encoding": "gzip", "If-Modified-Since": st.ModTime().UTC().Format(http.TimeFormat)}); w.Code != 304 {
		t.Errorf("revalidation: %d, want 304", w.Code)
	}

	// A rewritten source gets a new copy, not the old one.
	body2 := append(bytes.Clone(body), "Dialogue: new line\n"...)
	os.WriteFile(src, body2, 0o644)
	later := st.ModTime().Add(2 * time.Second)
	os.Chtimes(src, later, later)
	if w := get(gz); !bytes.Equal(gunzip(t, w.Body.Bytes()), body2) {
		t.Error("served the stale copy after the source changed")
	}

	// The sweep keeps a current copy and drops one whose source is gone.
	if n := s.sweepGzip(time.Now()); n != 0 {
		t.Errorf("sweep removed %d current copies", n)
	}
	os.Remove(src)
	if n := s.sweepGzip(time.Now()); n != 1 {
		t.Errorf("sweep removed %d, want the orphaned copy", n)
	}
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Error("orphaned copy still there")
	}
}

// Fonts outside the subtitle folder, and small files, aren't cached.
func TestServeCompressibleOnlyCachesSubsFolder(t *testing.T) {
	data := t.TempDir()
	s := &Server{DataDir: data, Log: logx.New(10, false)}
	other := filepath.Join(t.TempDir(), "x.ttf")
	os.WriteFile(other, bytes.Repeat([]byte("font"), 10000), 0o644)
	r := httptest.NewRequest("GET", "/api/files/1/fonts/x.ttf", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	s.serveCompressible(w, r, other)
	if w.Code != 200 || w.Header().Get("Content-Type") != "font/ttf" {
		t.Errorf("%d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if _, err := os.Stat(filepath.Join(data, "subs", "gz")); !os.IsNotExist(err) {
		t.Error("cached a file from outside the subtitle folder")
	}
}

func TestCompressibleFileRoutes(t *testing.T) {
	for p, want := range map[string]bool{
		"/api/files/3/subs/2.ass":     true,
		"/api/files/3/subs/2":         true,
		"/api/files/3/fonts":          true,
		"/api/files/3/fonts/a.ttf":    true,
		"/api/files/3/direct":         false,
		"/api/files/3/hls/index.m3u8": false,
	} {
		if got := compressibleFileRoute(p); got != want {
			t.Errorf("compressibleFileRoute(%s) = %v", p, got)
		}
	}
	for p, want := range map[string]bool{
		"/api/files/3/direct":  true,
		"/api/files/3/stream":  true,
		"/api/files/3/fonts":   false,
		"/api/tv/5/stream":     true,
		"/api/tv/5":            false,
		"/api/me":              false,
		"/api/home":            false,
		"/api/admin/tv/files":  true,
		"/api/admin/backups/x": true,
	} {
		if got := slowExempt(p); got != want {
			t.Errorf("slowExempt(%s) = %v", p, got)
		}
	}
	if !compressible("font/ttf") || !compressible("font/otf") || compressible("font/woff2") {
		t.Error("compressible fonts")
	}
}
