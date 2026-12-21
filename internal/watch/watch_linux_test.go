package watch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lex/internal/logx"
)

type recorder struct {
	mu     sync.Mutex
	ids    []int64
	folder string
}

func (r *recorder) add(id int64, folder string) {
	r.mu.Lock()
	r.ids = append(r.ids, id)
	r.folder = folder
	r.mu.Unlock()
}
func (r *recorder) take() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := r.ids
	r.ids = nil
	return ids
}

// wait waits for a scan request, or reports none after a while.
func (r *recorder) wait(t *testing.T, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	if !want {
		deadline = time.Now().Add(400 * time.Millisecond)
	}
	for time.Now().Before(deadline) {
		if ids := r.take(); len(ids) > 0 {
			if !want {
				t.Fatalf("unexpected scan of %v", ids)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if want {
		t.Fatal("no scan requested")
	}
}

func newWatcher(t *testing.T) (*Watcher, *recorder) {
	r := &recorder{}
	w := New(logx.New(10, false), r.add)
	w.debounce = 100 * time.Millisecond
	t.Cleanup(w.Close)
	return w, r
}

func TestWatchLibraryFolders(t *testing.T) {
	root := t.TempDir()
	season := filepath.Join(root, "Show", "Season 1")
	if err := os.MkdirAll(season, 0o755); err != nil {
		t.Fatal(err)
	}
	w, r := newWatcher(t)
	w.Sync([]Lib{{ID: 4, Paths: []string{root}}})
	if st, ok := w.State(4); !ok || !st.Watching || st.Folders != 3 || !w.AllWatched() {
		t.Fatalf("state %+v ok %v", st, ok)
	}

	// A copy in progress (temporary name), then renamed into place.
	part := filepath.Join(season, "Show S01E01.mkv.part")
	os.WriteFile(part, []byte("x"), 0o644)
	r.wait(t, false)
	os.Rename(part, filepath.Join(season, "Show S01E01.mkv"))
	r.wait(t, true)

	r.mu.Lock()
	got := r.folder
	r.mu.Unlock()
	if got != filepath.Join(root, "Show") {
		t.Fatalf("import requested folder %q", got)
	}

	// Sidecars don't scan; a new folder is watched, along with what's in it.
	os.WriteFile(filepath.Join(season, "Show S01E01.en.srt"), []byte("x"), 0o644)
	r.wait(t, false)
	s2 := filepath.Join(root, "Show", "Season 2")
	os.Mkdir(s2, 0o755)
	r.wait(t, true)
	os.WriteFile(filepath.Join(s2, "Show S02E01.mkv"), []byte("x"), 0o644)
	r.wait(t, true)

	// A deleted episode scans; so does a folder moved in from elsewhere.
	os.Remove(filepath.Join(season, "Show S01E01.mkv"))
	r.wait(t, true)
	outside := filepath.Join(t.TempDir(), "Film (2001)")
	os.Mkdir(outside, 0o755)
	os.Rename(outside, filepath.Join(root, "Film (2001)"))
	r.wait(t, true)
	os.WriteFile(filepath.Join(root, "Film (2001)", "Film (2001).mp4"), []byte("x"), 0o644)
	r.wait(t, true)

	// Turned off: nothing is watched.
	w.Sync(nil)
	if _, ok := w.State(4); ok || w.AllWatched() {
		t.Fatal("still watching after Sync(nil)")
	}
	os.WriteFile(filepath.Join(season, "Show S01E02.mkv"), []byte("x"), 0o644)
	r.wait(t, false)
}

// A library with more folders than the budget isn't watched at all.
func TestWatchBudget(t *testing.T) {
	old := watchBudget
	watchBudget = func() int { return 3 }
	t.Cleanup(func() { watchBudget = old })
	small, big := t.TempDir(), t.TempDir()
	os.Mkdir(filepath.Join(small, "A"), 0o755)
	for _, d := range []string{"A", "B", "C"} {
		os.Mkdir(filepath.Join(big, d), 0o755)
	}
	w, r := newWatcher(t)
	w.Sync([]Lib{{ID: 1, Paths: []string{small}}, {ID: 2, Paths: []string{big}}})
	if st, _ := w.State(1); !st.Watching {
		t.Errorf("small library: %+v", st)
	}
	if st, _ := w.State(2); st.Watching || !strings.Contains(st.Reason, "more folders") {
		t.Errorf("big library: %+v", st)
	}
	if w.AllWatched() {
		t.Error("AllWatched with a library unwatched")
	}
	os.WriteFile(filepath.Join(big, "A", "x.mkv"), []byte("x"), 0o644)
	r.wait(t, false)
	os.WriteFile(filepath.Join(small, "A", "x.mkv"), []byte("x"), 0o644)
	r.wait(t, true)

	// A missing folder is reported, not watched.
	w.Sync([]Lib{{ID: 3, Paths: []string{filepath.Join(small, "gone")}}})
	if st, _ := w.State(3); st.Watching || st.Reason == "" {
		t.Errorf("missing folder: %+v", st)
	}
}
