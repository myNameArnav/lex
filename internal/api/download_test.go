package api

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestDownload(t *testing.T) {
	f := newAccessFixture(t)
	path := "/api/files/" + strconv.FormatInt(f.privateMovieFile, 10) + "/download/Am%C3%A9lie%20%22x%22.mp4"
	get := func(method, token, rng string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://lex.test"+path, nil)
		r.Header.Set("X-Lex-Token", token)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	w := get("GET", f.all, "")
	if w.Code != 200 || w.Body.String() != "not really a video" {
		t.Fatalf("%d %q", w.Code, w.Body)
	}
	kind, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != `Amélie "x".mp4` {
		t.Errorf("saved as %q (%v)", w.Header().Get("Content-Disposition"), err)
	}
	// An interrupted download goes on where it stopped.
	if w := get("GET", f.all, "bytes=4-"); w.Code != http.StatusPartialContent || w.Body.String() != "really a video" {
		t.Errorf("resumed: %d %q", w.Code, w.Body)
	}
	if w := get("HEAD", f.all, ""); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD: %d %q", w.Code, w.Body)
	}
	if w := get("GET", "", ""); w.Code != 401 {
		t.Errorf("signed out: %d", w.Code)
	}
	if n := f.s.Sess.Active(); n != 0 {
		t.Errorf("a download counts as %d plays", n)
	}
}
