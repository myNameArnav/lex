package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMediaToolAt(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "lex")
	if err := os.Mkdir(filepath.Join(root, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if got := mediaToolAt(exe, name); got != name {
			t.Fatalf("missing tool: got %q, want PATH lookup for %q", got, name)
		}
		path := filepath.Join(root, "bin", name)
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		if got := mediaToolAt(exe, name); got != path {
			t.Fatalf("bundled tool: got %q, want %q", got, path)
		}
	}
}
