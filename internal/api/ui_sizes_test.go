//go:build uisizes

package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestUISizes compares response bodies with the same precompression, content
// negotiation and small-file gzip fallback that a release uses. No server is
// started. See CONTRIBUTING.md for the opt-in command.
func TestUISizes(t *testing.T) {
	cmd := exec.Command("bun", "scripts/ui-sizes.mjs", t.TempDir())
	cmd.Dir = "../.."
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var variants []struct {
		Name, Root string
		Groups     map[string][]string
	}
	if err := json.Unmarshal(data, &variants); err != nil {
		t.Fatal(err)
	}

	fmt.Println("variant\tscope\tfiles\traw\tgzip\tbr\tgzip+br")
	for _, v := range variants {
		s := &Server{Web: os.DirFS(v.Root)}
		if err := s.loadStatic(); err != nil {
			t.Fatal(err)
		}
		// Compare the server's hints against Bun's parsed static imports.
		index := string(s.static["/index.html"].body)
		for _, file := range v.Groups["JS"] {
			if file == "js/app.js" {
				continue
			}
			preload := strings.Contains(index, `rel="modulepreload" href="`+s.versioned("/"+file)+`"`)
			if preload != slices.Contains(v.Groups["initial"], file) {
				t.Errorf("%s: incorrect startup preload for %s", v.Name, file)
			}
		}
		for _, group := range []string{"initial", "+player", "+admin", "+pocket", "JS", "CSS", "all"} {
			files := v.Groups[group]
			if len(files) == 0 {
				t.Fatalf("%s has no files for %s", v.Name, group)
			}
			fmt.Printf("%s\t%s\t%d", v.Name, group, len(files))
			for _, accept := range []string{"identity", "gzip", "br", "gzip, br"} {
				fmt.Printf("\t%d", uiBytes(t, s, files, accept))
			}
			fmt.Println()
		}
	}
}

func uiBytes(t *testing.T, s *Server, files []string, accept string) int64 {
	t.Helper()
	var total int64
	for _, file := range files {
		r := httptest.NewRequest("HEAD", s.versioned("/"+file), nil)
		r.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		s.serveStatic(w, r)
		size := w.Result().ContentLength
		if w.Code != 200 || size <= 0 {
			t.Fatalf("%s %s: status %d, length %d", file, accept, w.Code, size)
		}
		total += size
	}
	return total
}
