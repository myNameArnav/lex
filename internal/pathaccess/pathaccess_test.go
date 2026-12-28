package pathaccess

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := func(name string, mode os.FileMode) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o755) })
		// Chmod after any children exist: see the calls below.
		if mode != 0o755 {
			if err := os.Chmod(p, mode); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}
	good := dir("good/Film (2020)", 0o755)
	dir("home/media", 0o755)
	home := dir("home", 0o600)
	if err := os.Symlink(filepath.Join(home, "media"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	unlisted := dir("unlisted", 0o300)
	dir("some/ok", 0o755)
	hidden := dir("some/hidden", 0o000)
	file := filepath.Join(good, "film.mkv")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, problem, at string
		ok                bool
	}{
		{good, "", "", true},
		{good + "/", "", "", true},
		{"/", "", "", true},
		{"media", Relative, "media", false},
		{filepath.Join(root, "nope", "deeper"), Missing, filepath.Join(root, "nope"), false},
		{file, NotFolder, file, false},
		{filepath.Join(home, "media"), Blocked, home, false},
		{filepath.Join(root, "link"), Blocked, home, false},
		{unlisted, Unreadable, unlisted, false},
		{filepath.Join(root, "some"), Partial, hidden, true},
	} {
		got := Check(tc.path)
		if tc.path == "/" {
			got.Problem, got.At = "", "" // a host may have private folders in /
		}
		if got.OK != tc.ok || got.Problem != tc.problem || got.At != tc.at || got.Path != filepath.Clean(tc.path) {
			t.Errorf("Check(%q) = %+v, want %q at %q", tc.path, got, tc.problem, tc.at)
		}
	}
}
