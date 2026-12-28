// Package pathaccess says whether this process can read a media folder and,
// if not, which folder on the way stops it. File permissions on the media
// are the usual reason a new library stays empty.
package pathaccess

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Problems a Result can name.
const (
	Relative   = "relative"   // the path isn't absolute
	Missing    = "missing"    // At doesn't exist (as far as this process sees)
	NotFolder  = "not-folder" // At is a file
	Blocked    = "blocked"    // At can't be entered, so what's inside can't be reached
	Unreadable = "unreadable" // At is the folder itself, and can't be listed
	Partial    = "partial"    // the folder is fine, but At inside it can't be read
	Failed     = "failed"     // anything else, such as an I/O error
)

// maxChildren bounds how many entries directly in the folder are checked.
const maxChildren = 2000

// Result is what Check found. OK is false for every problem but Partial.
type Result struct {
	Path    string `json:"path"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem"`
	At      string `json:"at"`
	Message string `json:"message"`
	// Skipped is how many entries directly in the folder can't be read.
	Skipped int `json:"skipped"`
	// UID is the user the check ran as.
	UID int `json:"uid"`
}

// Check reports whether this process can list path and what's directly in it.
func Check(path string) Result {
	r := Result{Path: filepath.Clean(path), UID: os.Getuid()}
	fail := func(problem, at, format string, a ...any) Result {
		r.Problem, r.At, r.Message = problem, at, fmt.Sprintf(format, a...)
		return r
	}
	if !filepath.IsAbs(path) {
		return fail(Relative, path, "%s isn't an absolute path", path)
	}
	at := "/"
	for _, name := range strings.Split(strings.Trim(r.Path, "/"), "/") {
		parent := at
		at = filepath.Join(at, name)
		st, err := os.Stat(at)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return fail(Missing, at, "there's no folder at %s", at)
		case errors.Is(err, os.ErrPermission):
			// Following a symlink can fail somewhere other than the parent.
			if target, lerr := os.Readlink(at); lerr == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(parent, target)
				}
				if sub := Check(target); !sub.OK {
					return fail(sub.Problem, sub.At, "%s links to %s: %s", at, target, sub.Message)
				}
			}
			return fail(Blocked, parent, "uid %d isn't allowed to enter %s", r.UID, parent)
		case err != nil:
			return fail(Failed, at, "can't open %s: %v", at, err)
		case !st.IsDir():
			return fail(NotFolder, at, "%s is a file, not a folder", at)
		}
	}
	if err := unix.Access(r.Path, unix.X_OK); err != nil {
		return fail(Unreadable, r.Path, "uid %d isn't allowed to read %s", r.UID, r.Path)
	}
	dir, err := os.Open(r.Path)
	if errors.Is(err, os.ErrPermission) {
		return fail(Unreadable, r.Path, "uid %d isn't allowed to read %s", r.UID, r.Path)
	} else if err != nil {
		return fail(Failed, r.Path, "can't open %s: %v", r.Path, err)
	}
	defer dir.Close()
	r.OK = true
	entries, _ := dir.ReadDir(maxChildren)
	first := ""
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || e.Name() == "lost+found" {
			continue
		}
		mode := uint32(unix.R_OK)
		if e.IsDir() {
			mode |= unix.X_OK
		}
		if p := filepath.Join(r.Path, e.Name()); errors.Is(unix.Access(p, mode), unix.EACCES) {
			r.Skipped++
			if first == "" {
				first = p
			}
		}
	}
	if r.Skipped > 0 {
		return fail(Partial, first, "uid %d can't read %d of the entries in %s, such as %s", r.UID, r.Skipped, r.Path, filepath.Base(first))
	}
	return r
}
