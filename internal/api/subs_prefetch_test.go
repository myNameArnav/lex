package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lex/internal/cache"
	"lex/internal/store"
	"lex/internal/stream"
)

// While the played file is copied to the SSD cache, its subtitle prefetch
// (a whole-file read) waits, and runs once the copy is done.
func TestSubsPrefetchWaitsForCacheCopy(t *testing.T) {
	s, _ := securityServer(t)
	cfg := s.St.Config()
	cfg.CacheEnabled, cfg.CacheDir, cfg.CacheMaxGB, cfg.CacheSpeedMBs, cfg.CacheMinFreeGB = true, t.TempDir(), 1, 1, 0
	s.St.SaveConfig(cfg)
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	s.Cache.OnCached = s.FileCached
	s.Subs = stream.NewSubs(t.TempDir(), "ffmpeg", "ffprobe", s.Log)
	src := filepath.Join(t.TempDir(), "Heat.mkv")
	os.WriteFile(src, make([]byte, 2<<20), 0o644)
	lib, _ := s.St.CreateLibrary("Movies", "movies", []string{filepath.Dir(src)})
	item, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Heat", Path: src})
	f := &store.File{ItemID: item, LibraryID: lib.ID, Path: src, Size: 2 << 20, Mtime: 1}
	if _, err := s.St.InsertFile(f); err != nil {
		t.Fatal(err)
	}
	waiting := func() bool {
		s.subsAfterCacheMu.Lock()
		defer s.subsAfterCacheMu.Unlock()
		return s.subsAfterCache[f.ID]
	}

	s.Cache.Request(f, "playing")
	s.prefetchSubs(f, nil)
	if !waiting() {
		t.Fatal("prefetch didn't wait for the cache copy")
	}
	deadline := time.Now().Add(10 * time.Second)
	for waiting() {
		if time.Now().After(deadline) {
			t.Fatal("prefetch still waiting after the copy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !s.Cache.IsCached(f.ID) {
		t.Fatal("not cached")
	}
	// Cached already: nothing to wait for.
	s.prefetchSubs(f, nil)
	if waiting() {
		t.Fatal("waited for a file that's already cached")
	}
}

func TestPreviewEndCancelsCopyAndDeferredSubtitles(t *testing.T) {
	s, _ := securityServer(t)
	cfg := s.St.Config()
	cfg.CacheEnabled, cfg.CacheOnPlay, cfg.CacheDir, cfg.CacheMaxGB, cfg.CacheMinFreeGB = true, true, t.TempDir(), 1, 0
	if _, err := s.St.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	// Hold the worker before its first read, as during sustained host load.
	s.Cache.Contended = func(int64) bool { return true }
	s.Sess = stream.NewManager(s.St, s.Log)
	s.Sess.OnPreviewEnd = s.PreviewEnded
	t.Cleanup(s.Sess.Shutdown)
	dir := t.TempDir()
	path := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(path, []byte("movie"), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := s.St.CreateLibrary("Movies", "movies", []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	it := &store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Movie", Path: path}
	id, err := s.St.InsertItem(it)
	if err != nil {
		t.Fatal(err)
	}
	f := &store.File{ItemID: id, LibraryID: lib.ID, Path: path, Size: 5, Mtime: 1}
	if _, err := s.St.InsertFile(f); err != nil {
		t.Fatal(err)
	}
	sess, err := s.Sess.Open(&stream.Session{ID: "preview", UserID: 1, ItemID: id, FileID: f.ID})
	if err != nil {
		t.Fatal(err)
	}
	s.cacheAround(it, f, 1, sess.Ended())
	s.prefetchSubs(f, sess.Ended())
	if !s.subsAfterCache[f.ID] {
		t.Fatal("subtitle prefetch did not wait")
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.Cache.Status().Current == nil {
		if time.Now().After(deadline) {
			t.Fatal("worker did not start")
		}
		time.Sleep(time.Millisecond)
	}
	s.Sess.Stop("preview", 1)
	if s.subsAfterCache[f.ID] || s.Cache.Pending(f.ID) {
		t.Fatal("abandoned work still pending")
	}
	for s.Cache.Status().Current != nil {
		if time.Now().After(deadline) {
			t.Fatal("worker did not stop")
		}
		time.Sleep(time.Millisecond)
	}
	if s.Cache.IsCached(f.ID) || s.Cache.Status().LastError != "" {
		t.Fatal("cancelled preview completed or recorded failure")
	}
}
