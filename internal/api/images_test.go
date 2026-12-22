package api

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lex/internal/meta"
	"lex/internal/store"
)

func TestCastImages(t *testing.T) {
	s, handler := securityServer(t)
	s.Images = meta.NewImageCache(t.TempDir())
	s.resizeSem = make(chan struct{}, 2)
	viewer, err := s.St.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	library, err := s.St.CreateLibrary("Movies", "movies", []string{"/srv/media"})
	if err != nil {
		t.Fatal(err)
	}
	portraitURL := "https://images.example.org/portrait.png"
	// Seed the existing download cache; the endpoint must serve this through the
	// same resize/cache pipeline as posters without reaching an external service.
	var portrait bytes.Buffer
	if err := png.Encode(&portrait, image.NewRGBA(image.Rect(0, 0, 480, 720))); err != nil {
		t.Fatal(err)
	}
	cacheName := fmt.Sprintf("%x", sha1.Sum([]byte(portraitURL)))[:20] + ".png"
	if err := os.WriteFile(filepath.Join(s.Images.Dir, cacheName), portrait.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	privateHost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("cast image reached a private address")
	}))
	defer privateHost.Close()
	item := &store.Item{LibraryID: library.ID, Kind: "movie", Title: "Sample film", Cast: []store.Person{
		{Name: "Director", Role: "Director"},
		{Name: "Performer", Image: portraitURL},
		{Name: "Private host", Image: privateHost.URL + "/portrait.png"},
		{Name: "Local file", Image: "file:///etc/passwd"},
	}}
	if _, err := s.St.InsertItem(item); err != nil {
		t.Fatal(err)
	}
	if err := s.St.SaveMetadata(item); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/items/%d/cast/", item.ID)
	for _, tc := range []struct {
		name, path string
		auth       bool
		want       int
	}{
		{"anonymous", base + "1/image", false, 401},
		{"viewer portrait", base + "1/image?w=160", true, 200},
		{"URL override ignored", base + "1/image?url=file:///etc/passwd", true, 200},
		{"missing portrait", base + "0/image", true, 404},
		{"out of range", base + "4/image", true, 404},
		{"negative index", base + "-1/image", true, 400},
		{"invalid index", base + "bad/image", true, 400},
		{"invalid item", "/api/items/bad/cast/1/image", true, 400},
		{"missing item", "/api/items/99999/cast/1/image", true, 404},
		{"private address", base + "2/image", true, 404},
		{"local file", base + "3/image", true, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://lex.test"+tc.path, nil)
			r.Header.Set("Accept-Encoding", "gzip")
			if tc.auth {
				r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 {
				if ce := w.Header().Get("Content-Encoding"); ce != "" {
					t.Fatalf("portrait served with Content-Encoding %q", ce)
				}
				if !strings.HasPrefix(w.Header().Get("Cache-Control"), "private,") {
					t.Fatal("portrait response must remain private")
				}
				cfg, _, err := image.DecodeConfig(w.Body)
				if err != nil {
					t.Fatal(err)
				}
				wantWidth := 480
				if strings.Contains(tc.path, "w=160") {
					wantWidth = 160
				}
				if cfg.Width != wantWidth || cfg.Height != wantWidth*3/2 {
					t.Fatalf("portrait size = %dx%d", cfg.Width, cfg.Height)
				}
			}
		})
	}
}

func TestMetadataPosterProxy(t *testing.T) {
	s, handler := securityServer(t)
	s.Images = meta.NewImageCache(t.TempDir())
	s.resizeSem = make(chan struct{}, 2)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := s.St.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	viewerToken, _ := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")
	posterURL := "https://image.tmdb.org/t/p/w185/poster.png"
	var poster bytes.Buffer
	if err := png.Encode(&poster, image.NewRGBA(image.Rect(0, 0, 185, 278))); err != nil {
		t.Fatal(err)
	}
	cacheName := fmt.Sprintf("%x", sha1.Sum([]byte(posterURL)))[:20] + ".png"
	if err := os.WriteFile(filepath.Join(s.Images.Dir, cacheName), poster.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if got := metaPosterURL(posterURL); got != "/api/admin/metadata/poster?url=https%3A%2F%2Fimage.tmdb.org%2Ft%2Fp%2Fw185%2Fposter.png" {
		t.Fatalf("metaPosterURL = %q", got)
	}
	if metaPosterURL("") != "" {
		t.Fatal("an empty poster must stay empty")
	}
	for _, tc := range []struct {
		name, url, token string
		want             int
	}{
		{"anonymous", posterURL, "", 401},
		{"viewer", posterURL, viewerToken, 403},
		{"admin", posterURL, adminToken, 200},
		{"host not allowed", "https://example.org/poster.png", adminToken, 400},
		{"lookalike host", "https://image.tmdb.org.example.org/poster.png", adminToken, 400},
		{"explicit port", "https://image.tmdb.org:8443/poster.png", adminToken, 400},
		{"credentials", "https://user:pw@image.tmdb.org/poster.png", adminToken, 400},
		{"file scheme", "file:///etc/passwd", adminToken, 400},
		{"missing url", "", adminToken, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://lex.test"+"/api/admin/metadata/poster?url="+url.QueryEscape(tc.url), nil)
			r.Header.Set("Accept-Encoding", "gzip")
			if tc.token != "" {
				r.AddCookie(&http.Cookie{Name: "lex_token", Value: tc.token})
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 {
				if ce := w.Header().Get("Content-Encoding"); ce != "" {
					t.Fatalf("poster served with Content-Encoding %q", ce)
				}
				if !strings.HasPrefix(w.Header().Get("Cache-Control"), "private,") {
					t.Fatal("poster response must be private")
				}
				if cfg, _, err := image.DecodeConfig(w.Body); err != nil || cfg.Width != 185 {
					t.Fatalf("poster = %+v, %v", cfg, err)
				}
			}
		})
	}
}

func TestResizedFormatFollowsAccept(t *testing.T) {
	s, _ := securityServer(t)
	s.Images = &meta.ImageCache{Dir: t.TempDir()}
	s.resizeSem = make(chan struct{}, 1)
	src := image.NewRGBA(image.Rect(0, 0, 600, 900))
	for y := 0; y < 900; y++ {
		for x := 0; x < 600; x++ {
			src.Pix[y*src.Stride+x*4], src.Pix[y*src.Stride+x*4+1], src.Pix[y*src.Stride+x*4+2], src.Pix[y*src.Stride+x*4+3] = uint8(x), uint8(y), 128, 255
		}
	}
	var encoded bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&encoded, src); err != nil {
		t.Fatal(err)
	}
	poster := filepath.Join(t.TempDir(), "poster.png")
	if err := os.WriteFile(poster, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	get := func(target, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		w := httptest.NewRecorder()
		s.serveImage(w, r, poster)
		return w
	}
	for _, tc := range []struct {
		name, accept, typ string
		width             int
	}{
		{"Chrome", "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8", "image/webp", 320},
		{"Firefox", "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5", "image/webp", 320},
		{"no WebP", "image/png,image/*;q=0.8", "image/jpeg", 320},
		{"no Accept", "", "image/jpeg", 320},
		{"lookalike type", "image/webpx", "image/jpeg", 320},
		{"cached WebP", "image/webp", "image/webp", 320},
		{"small bucket", "image/webp", "image/webp", 160},
	} {
		w := get(fmt.Sprintf("/x?w=%d", tc.width), tc.accept)
		if w.Code != 200 || w.Header().Get("Content-Type") != tc.typ || w.Header().Get("Vary") != "Accept" {
			t.Fatalf("%s: %d %q vary %q", tc.name, w.Code, w.Header().Get("Content-Type"), w.Header().Get("Vary"))
		}
		cfg, format, err := image.DecodeConfig(w.Body)
		if err != nil || cfg.Width != tc.width || cfg.Height != tc.width*3/2 || "image/"+format != tc.typ {
			t.Fatalf("%s: decoded %s %dx%d: %v", tc.name, format, cfg.Width, cfg.Height, err)
		}
	}
	// One file per width and format: repeat requests come from the cache.
	ents, _ := os.ReadDir(filepath.Join(s.Images.Dir, "r"))
	count := map[string]int{}
	for _, e := range ents {
		count[filepath.Ext(e.Name())]++
	}
	if len(ents) != 3 || count[".jpg"] != 1 || count[".webp"] != 2 {
		t.Fatalf("cache holds %v", count)
	}
	// Without a width the original is served as is, and nothing varies.
	if w := get("/x", "image/webp"); w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Vary") != "" {
		t.Fatalf("original: %q vary %q", w.Header().Get("Content-Type"), w.Header().Get("Vary"))
	}
}

// One-pixel stripes average to flat grey when scaled down properly; an
// aliasing scaler turns them into bands.
func TestScaleArtDoesNotAlias(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 2000, 3000))
	for y := 0; y < 3000; y++ {
		for x := 0; x < 2000; x += 2 {
			src.Pix[y*src.Stride+x] = 255
		}
	}
	for _, w := range []int{160, 320, 640} {
		dst := image.NewRGBA(image.Rect(0, 0, w, w*3/2))
		scaleArt(dst, src)
		lo, hi := 255, 0
		for i := 0; i < len(dst.Pix); i += 4 {
			lo, hi = min(lo, int(dst.Pix[i])), max(hi, int(dst.Pix[i]))
		}
		if lo < 112 || hi > 144 {
			t.Errorf("%dw: stripes came out %d to %d, want about 128", w, lo, hi)
		}
	}
}

func TestBoxShrinkEdges(t *testing.T) {
	// 5x3 by 2: blocks of 2x2, then 1-wide and 1-tall partial blocks.
	src := image.NewRGBA(image.Rect(0, 0, 5, 3))
	for i := range 15 {
		src.Pix[i*4], src.Pix[i*4+3] = uint8(i*10), 255
	}
	got := boxShrink(src, 2)
	var reds []int
	for i := 0; i < len(got.Pix); i += 4 {
		reds = append(reds, int(got.Pix[i]))
	}
	// Row 0: (0,10,50,60)/4=30, (20,30,70,80)/4=50, (40,90)/2=65. Row 1: (100,110)/2, (120,130)/2, 140.
	if fmt.Sprint(reds) != "[30 50 65 105 125 140]" || got.Rect.Dx() != 3 || got.Pix[3] != 255 {
		t.Fatalf("got %v (%v)", reds, got.Rect)
	}
}

// Averaging the planes matches converting to RGB first and averaging that,
// for every chroma layout and for sub-images that start at odd offsets.
func TestBoxShrinkYCbCrMatchesRGBA(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410} {
		full := image.NewYCbCr(image.Rect(0, 0, 103, 77), ratio)
		for i := range full.Y {
			full.Y[i] = uint8(60 + rng.IntN(130))
		}
		// A steep sawtooth in chroma, so reading the wrong chroma sample shows.
		for i := range full.Cb {
			cx, cy := i%full.CStride, i/full.CStride
			full.Cb[i], full.Cr[i] = uint8(90+(cx*13+cy*5)%76), uint8(90+(cx*7+cy*11)%76)
		}
		for _, sub := range []image.Rectangle{full.Rect, image.Rect(3, 5, 100, 70)} {
			src := full.SubImage(sub).(*image.YCbCr)
			for _, k := range []int{2, 3, 7} {
				got := image.NewRGBA(image.Rect(0, 0, (sub.Dx()+k-1)/k, (sub.Dy()+k-1)/k))
				draw.Draw(got, got.Rect, boxShrinkYCbCr(src, k), image.Point{}, draw.Src)
				rgba := image.NewRGBA(image.Rect(0, 0, sub.Dx(), sub.Dy()))
				draw.Draw(rgba, rgba.Rect, src, sub.Min, draw.Src)
				want := boxShrink(rgba, k)
				worst := 0
				for i := range want.Pix {
					worst = max(worst, abs(int(got.Pix[i])-int(want.Pix[i])))
				}
				if worst > 3 {
					t.Errorf("%v %v k=%d: off by up to %d", ratio, sub, k, worst)
				}
			}
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func TestNativeSizeWebP(t *testing.T) {
	s := &Server{Images: meta.NewImageCache(t.TempDir()), resizeSem: make(chan struct{}, 1)}
	src := filepath.Join(s.Images.Dir, "backdrop.jpg")
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 160, 90)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{160, 320} {
		path, err := s.resized(context.Background(), src, width, true)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "webp" || cfg.Width != 160 || cfg.Height != 90 || len(data) >= buf.Len() {
			t.Fatalf("width %d: %s %dx%d, %d bytes: %v", width, format, cfg.Width, cfg.Height, len(data), err)
		}
		// An older cached variant can also be larger than the source.
		if err := os.WriteFile(path, make([]byte, buf.Len()+1), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := s.resized(context.Background(), src, width, true); err != nil || got != src {
			t.Fatalf("larger cached variant: %q, %v", got, err)
		}
	}
	if got, err := s.resized(context.Background(), src, 160, false); err != nil || got != src {
		t.Fatalf("JPEG fallback: %q, %v", got, err)
	}
}

// Artwork nobody waits for any more isn't encoded, and doesn't hold up the
// artwork of the page opened next.
func TestResizeSkipsAbandonedRequests(t *testing.T) {
	s := &Server{Images: meta.NewImageCache(t.TempDir()), resizeSem: make(chan struct{}, 1)}
	src := filepath.Join(t.TempDir(), "poster.jpg")
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 500, 750)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	s.resizeSem <- struct{}{} // another image is being encoded
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.resized(ctx, src, 320, true)
		done <- err
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting request: %v, want it cancelled", err)
	}
	<-s.resizeSem
	if _, err := s.resized(ctx, src, 320, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("abandoned request with a free slot: %v, want it cancelled", err)
	}
	if _, err := s.resized(context.Background(), src, 320, true); err != nil {
		t.Fatal(err)
	}
}
