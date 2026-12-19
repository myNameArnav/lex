package trickplay

import (
	"sync"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/store"
)

// Forget, called from API requests, may run while the loop looks for work
// (run with -race).
func TestPendingWhileForgetting(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.CreateLibrary("Movies", "movies", []string{t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	item, err := st.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Clip", Path: "clip"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.InsertFile(&store.File{ItemID: item, LibraryID: lib.ID, Path: "/clip.mkv", Size: 1, Mtime: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveProbe(id, &store.MediaInfo{Duration: 120, Streams: []store.Stream{{Type: "video", Codec: "h264"}}}, ""); err != nil {
		t.Fatal(err)
	}
	g := &Generator{st: st, log: logx.New(10, false), dir: t.TempDir(), failed: map[int64]time.Time{}}
	if n := len(g.pending()); n != 1 {
		t.Fatalf("%d files pending, want 1", n)
	}
	g.failed[id] = time.Now()
	if n := len(g.pending()); n != 0 {
		t.Fatalf("file that just failed is pending (%d)", n)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			g.Forget(id)
			g.mu.Lock()
			g.failed[id] = time.Now()
			g.mu.Unlock()
		}
	}()
	for range 200 {
		g.pending()
	}
	wg.Wait()
}
