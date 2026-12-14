package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lex/internal/store"
)

func TestPlaylistAPI(t *testing.T) {
	s, h := securityServer(t)
	ann, err := s.St.CreateUser("ann", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s.St.CreateUser("bob", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	annTok, _ := s.St.CreateToken(ann.ID, "Test", "127.0.0.1")
	bobTok, _ := s.St.CreateToken(bob.ID, "Test", "127.0.0.1")
	movies, _ := s.St.CreateLibrary("Movies", "movies", []string{"/srv/movies"})
	private, _ := s.St.CreateLibrary("Private", "movies", []string{"/srv/private"})
	if err := s.St.SetLibraryAccess(ann.ID, false, []int64{movies.ID}); err != nil {
		t.Fatal(err)
	}
	movie := &store.Item{LibraryID: movies.ID, Kind: "movie", Title: "Open"}
	hidden := &store.Item{LibraryID: private.ID, Kind: "movie", Title: "Hidden"}
	for _, it := range []*store.Item{movie, hidden} {
		if _, err := s.St.InsertItem(it); err != nil {
			t.Fatal(err)
		}
	}

	do := func(method, path, token, body string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(method, "http://lex.test"+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
		r.Header.Set("Origin", "http://lex.test")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}

	if code, _ := do("POST", "/api/playlists", annTok, `{"name":"  "}`); code != 400 {
		t.Fatalf("unnamed playlist: %d", code)
	}
	if code, _ := do("POST", "/api/playlists", annTok, fmt.Sprintf(`{"name":"x","itemId":%d}`, hidden.ID)); code != 404 {
		t.Fatalf("playlist from a hidden title: %d", code)
	}
	code, out := do("POST", "/api/playlists", annTok, fmt.Sprintf(`{"name":" Friday ","itemId":%d}`, movie.ID))
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	p := out["playlist"].(map[string]any)
	if p["name"] != "Friday" || p["count"].(float64) != 1 || out["added"].(float64) != 1 {
		t.Fatalf("created: %v", out)
	}
	path := fmt.Sprintf("/api/playlists/%d", int64(p["id"].(float64)))

	if code, _ := do("POST", path+"/items", annTok, fmt.Sprintf(`{"itemId":%d}`, hidden.ID)); code != 404 {
		t.Fatalf("add a hidden title: %d", code)
	}
	if code, out := do("POST", path+"/items", annTok, fmt.Sprintf(`{"itemId":%d}`, movie.ID)); code != 200 || out["added"].(float64) != 0 {
		t.Fatalf("add again: %d %v", code, out)
	}
	for _, c := range []struct{ method, body string }{{"GET", ""}, {"PUT", `{"name":"mine"}`}, {"DELETE", ""}, {"POST", fmt.Sprintf(`{"itemId":%d}`, movie.ID)}} {
		target := path
		if c.method == "POST" {
			target += "/items"
		}
		if code, _ := do(c.method, target, bobTok, c.body); code != 404 {
			t.Fatalf("bob %s ann's playlist: %d", c.method, code)
		}
	}
	if code, out := do("GET", "/api/playlists", bobTok, ""); code != 200 || len(out["playlists"].([]any)) != 0 {
		t.Fatalf("bob's list: %d %v", code, out)
	}

	if code, out := do("PUT", path, annTok, fmt.Sprintf(`{"name":"Saturday","itemIds":[%d]}`, hidden.ID)); code != 400 {
		t.Fatalf("order with a foreign title: %d %v", code, out)
	}
	if code, out := do("PUT", path, annTok, `{"name":"Saturday","itemIds":[]}`); code != 200 || out["playlist"].(map[string]any)["count"].(float64) != 0 {
		t.Fatalf("rename and empty: %d %v", code, out)
	}
	code, out = do("GET", path, annTok, "")
	if code != 200 || out["playlist"].(map[string]any)["name"] != "Saturday" || len(out["items"].([]any)) != 0 {
		t.Fatalf("get: %d %v", code, out)
	}
	if code, _ := do("DELETE", path, annTok, ""); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := do("GET", path, annTok, ""); code != 404 {
		t.Fatalf("deleted playlist: %d", code)
	}
}
