package trickplay

import (
	"os"
	"path/filepath"
	"testing"

	"lex/internal/store"
)

// A file that reuses a deleted file's id must get different sheet URLs, so
// Meta's Version has to follow the file, not the id.
func TestMetaVersionFollowsFile(t *testing.T) {
	g := &Generator{dir: t.TempDir()}
	for _, f := range []*store.File{{ID: 7, Mtime: 100}, {ID: 7, Mtime: 200}} {
		dir := g.fileDir(f)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(`{"interval":30,"count":1,"sheets":1}`), 0o644); err != nil {
			t.Fatal(err)
		}
		m, _, err := g.Meta(f)
		if err != nil {
			t.Fatal(err)
		}
		if m.Version != f.Mtime {
			t.Fatalf("version %d, want %d", m.Version, f.Mtime)
		}
	}
}
