package api

import (
	"os"
	"path/filepath"
	"testing"

	"lex/internal/meta"
)

// Clearing the image cache keeps artwork uploaded with Edit details: it
// can't be fetched again like the rest.
func TestClearImagesKeepsUploads(t *testing.T) {
	s, h := securityServer(t)
	s.Images = meta.NewImageCache(t.TempDir())
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	tok, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	for _, name := range []string{"upload-0123456789abcdef0123.jpg", "fetched.jpg", "thumb-1.jpg"} {
		if err := os.WriteFile(filepath.Join(s.Images.Dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if w := adminRequest(t, h, tok, "POST", "/api/admin/cache/clear", `{"kind":"images"}`); w.Code != 200 {
		t.Fatalf("clear: %d %s", w.Code, w.Body)
	}
	ents, _ := os.ReadDir(s.Images.Dir)
	if len(ents) != 1 || ents[0].Name() != "upload-0123456789abcdef0123.jpg" {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf("left %v, want only the upload", names)
	}
}
