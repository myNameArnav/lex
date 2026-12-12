package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // logo formats
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Channel logos come from IPTV playlists, on hosts the page's security
// policy (img-src 'self') won't load from, and loading them straight from
// the browser would tell the IPTV host every viewer's address. The server
// fetches them instead, once, shrinks big ones, and serves them from its
// image cache under a same-origin URL.
//
// It isn't an open proxy: a logo URL is served only with a signature this
// process made when it put the URL in a response (logoSrc), so only logos
// from the admin's own lineup and playlists are fetched.

const (
	logoMaxBytes  = 2 << 20
	logoMaxPixels = 16_000_000
	logoWidth     = 256 // wider logos are scaled down to this
	logoTimeout   = 10 * time.Second
	logoRetry     = time.Hour // after a failed fetch
)

var (
	logoKeyOnce sync.Once
	logoKey     []byte
	logoFailed  sync.Map // url -> time.Time of the last failure
	logoSem     = make(chan struct{}, 4)
	logoFlight  sync.Map // url -> *sync.Mutex: one fetch per logo at a time
)

func logoMAC(u string) string {
	logoKeyOnce.Do(func() {
		logoKey = make([]byte, 32)
		rand.Read(logoKey)
	})
	m := hmac.New(sha256.New, logoKey)
	io.WriteString(m, u)
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// logoSrc is the same-origin URL that serves the logo at u ("" for none).
func logoSrc(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if p, err := url.Parse(u); err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil {
		return ""
	}
	return "/api/tv/logo?u=" + url.QueryEscape(u) + "&s=" + logoMAC(u)
}

// tvLogo serves a channel logo from the cache, fetching it first if needed.
func (s *Server) tvLogo(w http.ResponseWriter, r *http.Request) {
	u, sig := r.URL.Query().Get("u"), r.URL.Query().Get("s")
	if u == "" || !hmac.Equal([]byte(sig), []byte(logoMAC(u))) {
		writeErr(w, 404, "not found")
		return
	}
	p, err := s.fetchLogo(r.Context(), u)
	if err != nil {
		s.Log.Debugf("tv logo: %v", err)
		http.Error(w, "no logo", 404)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.Error(w, "no logo", 404)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

func (s *Server) logoPath(u string) string {
	h := sha1.Sum([]byte(u))
	return filepath.Join(s.Images.Dir, "logos", hex.EncodeToString(h[:10]))
}

// fetchLogo returns the cached logo at u, downloading it if needed.
func (s *Server) fetchLogo(ctx context.Context, u string) (string, error) {
	base := s.logoPath(u)
	find := func() string {
		for _, ext := range []string{".png", ".jpg", ".gif", ".webp"} {
			if _, err := os.Stat(base + ext); err == nil {
				return base + ext
			}
		}
		return ""
	}
	if p := find(); p != "" {
		return p, nil
	}
	mu, _ := logoFlight.LoadOrStore(u, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if p := find(); p != "" {
		return p, nil
	}
	if t, ok := logoFailed.Load(u); ok && time.Since(t.(time.Time)) < logoRetry {
		return "", errors.New("failed recently")
	}
	select {
	case logoSem <- struct{}{}:
		defer func() { <-logoSem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	data, ext, err := s.downloadLogo(u)
	if err != nil {
		logoFailed.Store(u, time.Now())
		return "", err
	}
	logoFailed.Delete(u)
	dir := filepath.Dir(base)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".logo-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return base + ext, os.Rename(tmp.Name(), base+ext)
}

// downloadLogo fetches u, checks it's an image of a sane size and scales a
// wide one down to logoWidth (as PNG, keeping transparency). It returns the
// bytes to store and their extension.
func (s *Server) downloadLogo(u string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), logoTimeout)
	defer cancel()
	if s.logoHostPrivate(u) {
		ctx = context.WithValue(ctx, logoPrivateKey{}, true)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "lex")
	resp, err := logoClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, logoMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > logoMaxBytes {
		return nil, "", errors.New("logo over 2 MB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("not an image: %w", err) // SVG and others are refused
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > logoMaxPixels {
		return nil, "", errors.New("logo dimensions out of range")
	}
	ext := map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif", "webp": ".webp"}[format]
	if ext == "" {
		return nil, "", errors.New("unsupported image format " + format)
	}
	if cfg.Width <= logoWidth {
		return data, ext, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, logoWidth, max(1, b.Dy()*logoWidth/b.Dx())))
	draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), ".png", nil
}

// logoHostPrivate reports whether u is on the same host as one of the
// admin's playlists or streams: then a private address is expected (an
// IPTV server on the LAN) and allowed. Otherwise logos must be public.
func (s *Server) logoHostPrivate(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	host := strings.ToLower(p.Hostname())
	cfg := s.St.Config()
	var urls []string
	for _, src := range cfg.TVSources {
		urls = append(urls, src.URL, src.GuideURL)
	}
	for _, st := range cfg.TVStreams {
		urls = append(urls, st.URL)
	}
	for _, x := range urls {
		if q, err := url.Parse(x); err == nil && x != "" && strings.ToLower(q.Hostname()) == host {
			return true
		}
	}
	return false
}

type logoPrivateKey struct{}

// logoClient checks every address it connects to (redirects and DNS
// included): never loopback, link-local (cloud metadata) or unspecified,
// and private only for a playlist's own host.
var logoClient = &http.Client{
	Timeout: logoTimeout,
	Transport: &http.Transport{
		DialContext:           dialLogo,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: logoTimeout,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          4,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("redirect to a non-web URL")
		}
		return nil
	},
}

// cgnat is 100.64.0.0/10 (RFC 6598): carrier NAT and Tailscale addresses,
// which net.IP counts as global but which reach other machines on the
// tailnet or the ISP's network, so they're treated like private ones.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func logoIPAllowed(ip net.IP, private bool) bool {
	switch {
	case ip.IsLoopback(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsUnspecified(), ip.IsMulticast(), !ip.IsGlobalUnicast() && !ip.IsPrivate():
		return false
	case ip.IsPrivate(), cgnat.Contains(ip):
		return private
	}
	return true
}

func dialLogo(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("logo host lookup failed")
	}
	private, _ := ctx.Value(logoPrivateKey{}).(bool)
	for _, ip := range ips {
		if !logoIPAllowed(ip.IP, private) {
			return nil, fmt.Errorf("logo address %s not allowed", ip.IP)
		}
	}
	var d net.Dialer
	return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}
