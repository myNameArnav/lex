package cache

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/store"
)

func mediaFile(t *testing.T, st *store.Store, item int64, name string) *store.File {
	t.Helper()
	src := filepath.Join(t.TempDir(), name)
	data := bytes.Repeat([]byte{7}, 3<<20)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return addFile(t, st, item, src, int64(len(data)))
}

func within(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not within %v", what, d)
		}
	}
}

// On an overloaded server the copy of a file being played goes on, also
// when another copy was held before it. That one follows afterwards.
func TestOverloadedCopiesWhatPlays(t *testing.T) {
	c, st, item := testCache(t, 0)
	c.aside = 100 * time.Millisecond
	next, played := mediaFile(t, st, item, "next.mkv"), mediaFile(t, st, item, "played.mkv")
	var high atomic.Bool
	high.Store(true)
	c.Overloaded = func(string) bool { return high.Load() }
	c.Playing = func(id int64) (float64, bool) { return -1, id == played.ID }

	c.Request(next, "next")
	within(t, 3*time.Second, "the first copy starts", func() bool { return c.Status().Current != nil })
	time.Sleep(300 * time.Millisecond)
	if c.IsCached(next.ID) || c.Status().Current == nil {
		t.Fatal("copied on an overloaded server though nobody plays it")
	}
	c.RequestPlayback(played, make(chan struct{}))
	within(t, 5*time.Second, "the played file's copy", func() bool { return c.IsCached(played.ID) })
	if c.IsCached(next.ID) {
		t.Fatal("the held copy went on")
	}
	high.Store(false)
	within(t, 5*time.Second, "the held copy", func() bool { return c.IsCached(next.ID) })
	if e := c.Status().LastError; e != "" {
		t.Errorf("error %q", e)
	}
}

// A copy that has to wait evicts nothing yet.
func TestOverloadedEvictsNothing(t *testing.T) {
	c, st, item := testCache(t, 0)
	old, f := addFile(t, st, item, "/m/old.mkv", 1<<30), mediaFile(t, st, item, "new.mkv")
	if _, err := c.db().Exec(`INSERT INTO cache_entries(file_id,path,size,src_mtime,added_at,last_access,reason) VALUES(?,?,?,1,1,1,'playing')`,
		old.ID, filepath.Join(c.Dir(), "old.mkv"), old.Size); err != nil {
		t.Fatal(err)
	}
	kept := func() (n int) {
		c.db().QueryRow(`SELECT COUNT(*) FROM cache_entries WHERE file_id=?`, old.ID).Scan(&n)
		return n
	}
	var high atomic.Bool
	high.Store(true)
	c.Overloaded = func(string) bool { return high.Load() }
	c.Request(f, "next")
	within(t, 3*time.Second, "the copy starts", func() bool { return c.Status().Current != nil })
	time.Sleep(300 * time.Millisecond)
	if kept() != 1 {
		t.Fatal("evicted for a copy that waits")
	}
	high.Store(false)
	within(t, 5*time.Second, "the copy", func() bool { return c.IsCached(f.ID) })
	if kept() != 0 {
		t.Error("nothing was evicted for it")
	}
}

// Only a busy drive that the copy uses holds it.
func TestOverloadedDrive(t *testing.T) {
	c, st, item := testCache(t, 0)
	f := mediaFile(t, st, item, "film.mkv")
	var busy atomic.Value
	busy.Store(filepath.Dir(f.Path))
	c.Overloaded = func(path string) bool { return strings.HasPrefix(path, busy.Load().(string)) }
	c.Request(f, "next")
	waiting := func() bool { j := c.Status().Current; return j != nil && j.Waiting }
	within(t, 3*time.Second, "waits for its source", waiting)
	busy.Store(c.Dir())
	time.Sleep(1200 * time.Millisecond)
	if !waiting() {
		t.Fatal("copied to a busy drive")
	}
	busy.Store("/another/drive")
	within(t, 5*time.Second, "the copy", func() bool { return c.IsCached(f.ID) })
}
