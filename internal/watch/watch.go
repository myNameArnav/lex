// Package watch picks up new and changed media without waiting for the
// periodic rescan: it watches library folders (inotify on Linux) and asks
// for a scan of a library a short while after changes in it stop.
//
// It is best effort. A library on a network or FUSE filesystem (changes
// made on another machine aren't reported), one with more folders than the
// watch budget allows, or any system without inotify is simply not watched,
// and the periodic scan covers it.
package watch

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/library"
	"lex/internal/logx"
)

// Debounce is how long a library must be quiet after a change before it's
// scanned, so a copy (which reports every write) is scanned once, when done.
const Debounce = 10 * time.Second

// Lib is a library to watch.
type Lib struct {
	ID    int64
	Paths []string
}

// State is whether a library is watched, and why not when it isn't.
type State struct {
	Watching bool   `json:"watching"`
	Reason   string `json:"reason,omitempty"`
	Folders  int    `json:"folders,omitempty"`
}

// Watcher watches libraries' folders and calls onChange(libraryID, folder) once a
// changed library has been quiet for Debounce.
type Watcher struct {
	log      *logx.Logger
	onChange func(libID int64, folder string)
	debounce time.Duration

	mu      sync.Mutex
	sig     string // the libraries the watches were built for
	dirty   bool   // events were lost: rebuild on the next Sync
	states  map[int64]State
	pending map[int64]*pending
	closed  bool

	sys sys // the platform's watches (watch_linux.go)
}

type pending struct {
	folder string // one title folder, or empty for a full pass
	last   time.Time
	timer  *time.Timer
}

// New returns a Watcher that watches nothing until Sync.
func New(log *logx.Logger, onChange func(libID int64, folder string)) *Watcher {
	return &Watcher{log: log, onChange: onChange, debounce: Debounce, states: map[int64]State{}, pending: map[int64]*pending{}}
}

// Sync watches exactly these libraries' folders (none to stop watching).
// The watches are rebuilt only when the set changed, or after events were
// lost; call it whenever libraries or the setting may have changed.
func (w *Watcher) Sync(libs []Lib) {
	sig := signature(libs)
	w.mu.Lock()
	if w.closed || sig == w.sig && !w.dirty {
		w.mu.Unlock()
		return
	}
	w.sig, w.dirty = sig, false
	w.mu.Unlock()
	states := w.rebuild(libs)
	w.mu.Lock()
	w.states = states
	w.mu.Unlock()
}

// State reports whether a library is watched (ok is false for one Sync
// wasn't given).
func (w *Watcher) State(libID int64) (s State, ok bool) {
	if w == nil {
		return State{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok = w.states[libID]
	return s, ok
}

// AllWatched reports whether there are libraries and every one is watched.
func (w *Watcher) AllWatched() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.states {
		if !s.Watching {
			return false
		}
	}
	return len(w.states) > 0
}

// Close stops watching; pending scans are dropped.
func (w *Watcher) Close() {
	w.mu.Lock()
	w.closed = true
	for id, p := range w.pending {
		p.timer.Stop()
		delete(w.pending, id)
	}
	w.mu.Unlock()
	w.rebuild(nil)
}

// changed notes a change in a library: it's scanned once quiet for debounce.
func (w *Watcher) changed(libID int64, folder string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if p := w.pending[libID]; p != nil {
		if p.folder != folder {
			p.folder = ""
		}
		p.last = time.Now() // fire re-arms the timer for the rest
		return
	}
	p := &pending{folder: folder, last: time.Now()}
	p.timer = time.AfterFunc(w.debounce, func() { w.fire(libID) })
	w.pending[libID] = p
}

func (w *Watcher) fire(libID int64) {
	w.mu.Lock()
	p := w.pending[libID]
	if p == nil {
		w.mu.Unlock()
		return
	}
	if wait := w.debounce - time.Since(p.last); wait > 0 {
		p.timer.Reset(wait)
		w.mu.Unlock()
		return
	}
	delete(w.pending, libID)
	w.mu.Unlock()
	w.onChange(libID, p.folder)
}

// lost notes that events were dropped (the kernel's queue overflowed):
// every watched library is scanned, and the watches are rebuilt on the
// next Sync, as folders created meanwhile aren't watched.
func (w *Watcher) lost(libs []Lib) {
	w.mu.Lock()
	w.dirty = true
	w.mu.Unlock()
	for _, l := range libs {
		w.changed(l.ID, "")
	}
}

func signature(libs []Lib) string {
	var b strings.Builder
	for _, l := range libs {
		paths := slices.Clone(l.Paths)
		slices.Sort(paths)
		b.WriteString(strings.Join(append([]string{strconv.FormatInt(l.ID, 10)}, paths...), "\x00"))
		b.WriteByte('\n')
	}
	return b.String()
}

// relevant reports whether a change to this entry can change the library:
// a video file (the scanner indexes nothing else), or a folder the scanner
// walks. Temporary names (movie.mkv.part, .!qB, rsync's hidden copies) aren't
// videos, so a download or copy counts once it's renamed into place.
func relevant(name string, dir bool) bool {
	if dir {
		return !skipDir(name)
	}
	return !strings.HasPrefix(name, ".") && library.IsVideo(name)
}

// skipDir reports whether a folder isn't watched: the ones the scanner skips.
func skipDir(name string) bool {
	return library.SkipDir(name) || strings.EqualFold(name, "bdmv") || strings.EqualFold(name, "video_ts")
}

// owners returns the libraries whose folders contain path.
func owners(libs []Lib, path string) []int64 {
	var out []int64
	for _, l := range libs {
		for _, root := range l.Paths {
			if within(root, path) {
				out = append(out, l.ID)
				break
			}
		}
	}
	return out
}

func within(root, path string) bool {
	root = filepath.Clean(root)
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

// titleFolder keeps a show's seasons, movie versions and extras together.
// Loose videos and events on the root itself need the whole library.
func titleFolder(lib Lib, path string, isDir bool) string {
	if !isDir {
		path = filepath.Dir(path)
	}
	for _, root := range lib.Paths {
		if !within(root, path) {
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return ""
		}
		first, _, _ := strings.Cut(rel, string(filepath.Separator))
		return filepath.Join(root, first)
	}
	return ""
}
