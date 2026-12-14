package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"lex/internal/meta"
	"lex/internal/store"
)

func TestEditDetails(t *testing.T) {
	s, h := securityServer(t)
	s.Images = meta.NewImageCache(t.TempDir())
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := s.St.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	viewerTok, _ := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")
	lib, err := s.St.CreateLibrary("Movies", "movies", []string{"/srv/media"})
	if err != nil {
		t.Fatal(err)
	}
	movie := &store.Item{LibraryID: lib.ID, Kind: "movie", Title: "home video", MetaStatus: store.MetaNotFound}
	if _, err := s.St.InsertItem(movie); err != nil {
		t.Fatal(err)
	}
	season := &store.Item{LibraryID: lib.ID, Kind: "season", Title: "Season 1"}
	if _, err := s.St.InsertItem(season); err != nil {
		t.Fatal(err)
	}

	do := func(method, path, token, ctype string, body io.Reader) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://lex.test"+path, body)
		r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
		r.Header.Set("Origin", "http://lex.test")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	details := fmt.Sprintf("/api/items/%d/details", movie.ID)
	put := func(token, body string) *httptest.ResponseRecorder {
		return do("PUT", details, token, "application/json", strings.NewReader(body))
	}

	if w := put(viewerTok, `{"title":"x"}`); w.Code != 403 {
		t.Fatalf("viewer edit: %d", w.Code)
	}
	for _, body := range []string{`{"title":"  "}`, `{"year":12}`, `{"reset":["cast"]}`, `{"genres":["` + strings.Repeat("g", 61) + `"]}`} {
		if w := put(adminTok, body); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if w := do("PUT", fmt.Sprintf("/api/items/%d/details", season.ID), adminTok, "application/json", strings.NewReader(`{"title":"x"}`)); w.Code != 400 {
		t.Fatalf("season edit: %d", w.Code)
	}
	w := put(adminTok, `{"title":" Grandma's 80th ","year":2003,"overview":"The whole family.","genres":["Home video"," home video ","Family"]}`)
	if w.Code != 200 {
		t.Fatalf("edit: %d %s", w.Code, w.Body)
	}
	var got store.Item
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "Grandma's 80th" || got.Year != 2003 || got.Overview != "The whole family." || strings.Join(got.Genres, ",") != "Home video,Family" {
		t.Fatalf("edited item: %+v", got)
	}
	if strings.Join(got.LockedFields, ",") != "genres,overview,title,year" {
		t.Fatalf("locked = %v", got.LockedFields)
	}

	// Artwork upload: re-encoded into the image cache, huge ones scaled down.
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2000, 4000))); err != nil {
		t.Fatal(err)
	}
	poster := fmt.Sprintf("/api/items/%d/image/poster", movie.ID)
	if w := do("PUT", poster, viewerTok, "image/png", bytes.NewReader(pic.Bytes())); w.Code != 403 {
		t.Fatalf("viewer upload: %d", w.Code)
	}
	if w := do("PUT", poster, adminTok, "image/png", strings.NewReader("not an image")); w.Code != 400 {
		t.Fatalf("junk upload: %d", w.Code)
	}
	if w := do("PUT", poster, adminTok, "image/png", io.LimitReader(zeros{}, maxArtworkUpload+10)); w.Code != 413 {
		t.Fatalf("oversized upload: %d", w.Code)
	}
	if w := do("PUT", fmt.Sprintf("/api/items/%d/image/thumb", movie.ID), adminTok, "image/png", bytes.NewReader(pic.Bytes())); w.Code != 400 {
		t.Fatalf("thumb upload: %d", w.Code)
	}
	if w := do("PUT", poster, adminTok, "image/png", bytes.NewReader(pic.Bytes())); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	it, err := s.St.Item(movie.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(it.Poster, "cache:upload-") || !strings.Contains(strings.Join(it.LockedFields, ","), "poster") {
		t.Fatalf("poster %q locked %v", it.Poster, it.LockedFields)
	}
	f, err := os.Open(s.Images.Path(it.Poster))
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(f)
	f.Close()
	if err != nil || format != "jpeg" || cfg.Width != 1500 || cfg.Height != 3000 {
		t.Fatalf("stored poster: %s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}
	if s.imageRef(it, "poster") != it.Poster {
		t.Fatal("uploaded poster isn't served")
	}

	// Reset hands fields back: the title and poster as they were before.
	if w := put(adminTok, `{"reset":["title","poster"]}`); w.Code != 200 {
		t.Fatalf("reset: %d %s", w.Code, w.Body)
	}
	if it, _ = s.St.Item(movie.ID); it.Title != "home video" || it.Poster != "" || it.MetaStatus != store.MetaPending {
		t.Fatalf("after reset: title %q poster %q status %d", it.Title, it.Poster, it.MetaStatus)
	}
}

// zeros is an endless reader of zero bytes.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
