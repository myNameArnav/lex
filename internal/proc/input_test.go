package proc

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"lex/internal/fftest"
)

// A library file can really be a playlist. FFmpeg must not fetch what it
// names.
func TestLocalInputStaysLocal_FFmpeg(t *testing.T) {
	fftest.Need(t)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	// FFmpeg only takes a file for an HLS playlist with the right extension.
	path := filepath.Join(t.TempDir(), "film.m3u8")
	list := "#EXTM3U\n#EXT-X-TARGETDURATION:5\n#EXTINF:5,\n" + srv.URL + "/a.ts\n#EXT-X-ENDLIST\n"
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := func(input ...string) {
		_ = exec.CommandContext(t.Context(), "ffprobe", append([]string{"-v", "error"}, input...)...).Run()
	}
	probe(LocalInput(path)...)
	if n := asked.Load(); n != 0 {
		t.Errorf("FFmpeg made %d requests for a local file", n)
	}
	// Without the list it does ask, so the check above means something.
	probe("-protocol_whitelist", "file,http,tcp", "-i", path)
	if asked.Load() == 0 {
		t.Error("the playlist names nothing FFmpeg would fetch")
	}
}

var inputFlag = regexp.MustCompile(`"-i",\s*([^,)}\s]+)`)

// Every FFmpeg input that isn't a pipe, a generator or Live TV goes through
// LocalInput.
func TestInputsAreLocal(t *testing.T) {
	// These read a live stream, which has its own protocol list, or Lex's pipe.
	other := map[string]bool{
		"api/tv_stream.go": true, "api/tv_restream.go": true, "proc/input.go": true,
	}
	root := ".."
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if other[filepath.ToSlash(rel)] {
			return nil
		}
		src, err := os.ReadFile(path)
		for _, m := range inputFlag.FindAllSubmatch(src, -1) {
			if s := string(m[1]); s[0] != '"' { // a pipe or a generator is written out
				t.Errorf("%s: -i %s doesn't go through proc.LocalInput", rel, s)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
