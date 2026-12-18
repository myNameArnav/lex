package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConnectionDownload(t *testing.T) {
	s, h := securityServer(t)
	const path = "/api/connection/download"
	if w := adminRequest(t, h, "", "POST", path, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request: %d", w.Code)
	}
	if _, err := s.St.CreateInitialAdmin("admin", "test-password-123"); err != nil {
		t.Fatal(err)
	}
	u, err := s.St.CreateUser("viewer", "test-password-456", false)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.St.CreateToken(u.ID, "Test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, nil)
	r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.Len() != 4<<20 || w.Result().ContentLength != int64(w.Body.Len()) {
		t.Fatalf("download: status %d, length %d, headers %v", w.Code, w.Body.Len(), w.Header())
	}
	if w.Header().Get("Content-Encoding") != "" || w.Header().Get("Content-Type") != "application/octet-stream" ||
		w.Header().Get("Cache-Control") != "no-store, no-transform" {
		t.Fatalf("unexpected download headers: %v", w.Header())
	}
}
