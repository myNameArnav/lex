package api

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"lex/internal/meta"
	"lex/internal/store"
)

func pngOf(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.NRGBA{200, 10, 10, 128})
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestTVLogoProxy(t *testing.T) {
	var hits atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/wide.png":
			w.Write(pngOf(800, 400))
		case "/small.png":
			w.Write(pngOf(100, 50))
		case "/logo.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer remote.Close()
	// The test server is on loopback, which the real dialer refuses.
	saved := logoClient.Transport
	logoClient.Transport = http.DefaultTransport
	defer func() { logoClient.Transport = saved }()

	s, h := securityServer(t)
	s.DataDir = t.TempDir()
	s.Images = meta.NewImageCache(filepath.Join(s.DataDir, "images"))
	user, _ := s.St.CreateUser("viewer", "test-password-123", false)
	token, _ := s.St.CreateToken(user.ID, "Test", "127.0.0.1")
	get := func(path string) *httptest.ResponseRecorder {
		return adminRequest(t, h, token, "GET", path, "")
	}

	wide := logoSrc(remote.URL + "/wide.png")
	if !strings.HasPrefix(wide, "/api/tv/logo?u=") {
		t.Fatalf("logoSrc = %q", wide)
	}
	for i := range 2 {
		w := get(wide)
		if w.Code != 200 {
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body)
		}
		cfg, format, err := image.DecodeConfig(w.Body)
		if err != nil || format != "png" || cfg.Width != logoWidth || cfg.Height != logoWidth/2 {
			t.Fatalf("request %d: %s %dx%d %v", i, format, cfg.Width, cfg.Height, err)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("fetched %d times, want once (then cached)", n)
	}
	if w := get(logoSrc(remote.URL + "/small.png")); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pngOf(100, 50)) {
		t.Errorf("small logo: %d, want it as it was", w.Code)
	}
	if w := get(logoSrc(remote.URL + "/logo.svg")); w.Code != 404 {
		t.Errorf("svg: %d, want 404", w.Code)
	}
	// Not an open proxy: an unsigned or re-signed URL is refused unfetched.
	before := hits.Load()
	other := remote.URL + "/small.png?x=1"
	_, sig, _ := strings.Cut(wide, "&s=")
	for _, p := range []string{"/api/tv/logo?u=" + url.QueryEscape(other), "/api/tv/logo?u=" + url.QueryEscape(other) + "&s=" + sig} {
		if w := get(p); w.Code != 404 {
			t.Errorf("%s: %d, want 404", p, w.Code)
		}
	}
	if hits.Load() != before {
		t.Error("fetched a URL it didn't sign")
	}
	for _, u := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "https://user:pw@example.com/a.png", "/relative.png"} {
		if got := logoSrc(u); got != "" {
			t.Errorf("logoSrc(%q) = %q", u, got)
		}
	}
}

func TestLogoAddresses(t *testing.T) {
	for _, c := range []struct {
		ip            string
		private, want bool
	}{
		{"93.184.216.34", false, true},
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"169.254.169.254", true, false},
		{"0.0.0.0", true, false},
		{"10.0.0.5", false, false},
		{"10.0.0.5", true, true},
		{"192.168.1.20", true, true},
		{"fd00::1", false, false},
		{"224.0.0.1", true, false},
		{"100.101.102.103", false, false}, // Tailscale / carrier NAT
		{"100.101.102.103", true, true},
		{"100.128.0.1", false, true}, // just outside 100.64.0.0/10
	} {
		if got := logoIPAllowed(net.ParseIP(c.ip), c.private); got != c.want {
			t.Errorf("logoIPAllowed(%s, private=%v) = %v", c.ip, c.private, got)
		}
	}
	s, _ := securityServer(t)
	c := s.St.Config()
	c.TVSources = []store.TVSource{{ID: "1", URL: "http://192.168.1.20:8080/playlist.m3u"}}
	s.St.SaveConfig(c)
	if !s.logoHostPrivate("http://192.168.1.20:8080/logos/a.png") || s.logoHostPrivate("http://192.168.1.21/a.png") {
		t.Error("private logos are allowed only from a playlist's own host")
	}
}
