package fftest

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A test that looks for ffmpeg itself and skips would be skipped in CI too,
// unnoticed: they all go through Need.
func TestOnlyNeedLooksForFFmpeg(t *testing.T) {
	seen := 0
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "fftest_test.go" {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			seen++
			if bytes.Contains(src, []byte("LookPath(")) && bytes.Contains(src, []byte(`"ffmpeg"`)) {
				t.Errorf("%s looks for ffmpeg itself: call fftest.Need(t) instead", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen == 0 {
		t.Fatal("no test files found")
	}
}
