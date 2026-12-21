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
	if _, n := g.pending(); n != 1 {
		t.Fatalf("%d files pending, want 1", n)
	}
	g.failed[id] = time.Now()
	if _, n := g.pending(); n != 0 {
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

func TestPreviewBatchOrderAndLimit(t *testing.T) {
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
	// Force a second page. The oldest file is a manual priority.
	_, err = st.DB().Exec(`WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<270)
	INSERT INTO files(item_id,library_id,path,size,mtime,added_at,info,duration,vcodec,probed_at)
	SELECT ?,?,'/clip'||x||'.mkv',1,1,x,'{}',120,'h264',1 FROM n`, item, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	g := &Generator{st: st, log: logx.New(10, false), dir: t.TempDir()}
	g.Prioritize(1)
	g.Prioritize(1)
	files, total := g.pending()
	if total != 270 || len(files) != previewBatch || files[0].ID != 1 || files[1].AddedAt != 270 || len(g.priority) != 1 {
		t.Fatalf("total %d batch %d priority %v", total, len(files), g.priority)
	}
	g.Busy = func() bool { return true }
	files, total = g.pending()
	if len(files) != 0 || total != 270 {
		t.Fatalf("busy returned %d of %d", len(files), total)
	}
}
