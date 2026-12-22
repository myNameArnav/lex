// Package fftest marks the tests that run the real FFmpeg.
package fftest

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Suffix ends the name of every test that calls Need, so CI's ffmpeg job can
// select them with -run without a list of names.
const Suffix = "_FFmpeg"

// RequireEnv makes these tests fail instead of skip. CI's ffmpeg job sets it.
const RequireEnv = "LEX_REQUIRE_FFMPEG"

// Need skips t when ffmpeg or ffprobe isn't installed. With RequireEnv set
// it fails t instead, and also if t skips later for any other reason.
func Need(t *testing.T) {
	t.Helper()
	if name, _, _ := strings.Cut(t.Name(), "/"); !strings.HasSuffix(name, Suffix) {
		t.Fatalf("%s needs FFmpeg, so its name must end in %s: CI finds these tests by name", name, Suffix)
	}
	required := os.Getenv(RequireEnv) != ""
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			if required {
				t.Fatalf("%s not installed, and %s is set", bin, RequireEnv)
			}
			t.Skip(bin + " not installed")
		}
	}
	if required {
		t.Cleanup(func() {
			if t.Skipped() {
				t.Errorf("skipped, but %s is set", RequireEnv)
			}
		})
	}
}
