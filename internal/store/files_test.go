package store

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"
)

// movieFixture makes a library with two movies, the first one watched and
// manually matched, and a file on it.
func movieFixture(t *testing.T) (st *Store, uid, oldItem, newItem, fileID int64) {
	t.Helper()
	st = testStore(t)
	lib, err := st.CreateLibrary("Movies", "movies", []string{"/m"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser("viewer", "correct horse battery staple", false)
	if err != nil {
		t.Fatal(err)
	}
	oldItem, _ = st.InsertItem(&Item{LibraryID: lib.ID, Kind: "movie", Title: "Heat", Year: 1995, Path: "/m/Heat"})
	newItem, _ = st.InsertItem(&Item{LibraryID: lib.ID, Kind: "movie", Title: "Heat", Year: 1995, Path: "/m/Heat#heat1995"})
	fileID, err = st.InsertFile(&File{ItemID: oldItem, LibraryID: lib.ID, Path: "/m/Heat/Heat.mkv", Size: 10, Mtime: 1})
	if err != nil {
		t.Fatal(err)
	}
	it, _ := st.Item(oldItem)
	it.ProviderIDs = map[string]string{"tmdb": "949", "source": "tmdb"}
	it.MetaLocked, it.MetaStatus, it.Title = true, MetaMatched, "Heat (Director's pick)"
	if err := st.SaveMetadata(it); err != nil {
		t.Fatal(err)
	}
	st.SaveProgress(u.ID, oldItem, 600)
	return st, u.ID, oldItem, newItem, fileID
}

func TestRelocateFileCarriesManualMatch(t *testing.T) {
	st, uid, oldItem, newItem, fileID := movieFixture(t)
	st.DB().Exec(`INSERT INTO history(user_id,item_id,file_id,started_at,ended_at) VALUES(?,?,?,1,2)`, uid, oldItem, fileID)
	if err := st.RelocateFile(fileID, "/m/Heat/Heat.1995.mkv", oldItem, newItem); err != nil {
		t.Fatal(err)
	}
	it, _ := st.Item(newItem)
	if !it.MetaLocked || it.ProviderIDs["tmdb"] != "949" || it.MetaStatus != MetaMatched || it.Title != "Heat (Director's pick)" {
		t.Fatalf("manual match not carried: %+v", it)
	}
	if ud, _ := st.GetUserData(uid, newItem); ud.Position != 600 {
		t.Fatalf("progress not carried: %+v", ud)
	}
	var n int
	st.DB().QueryRow(`SELECT COUNT(*) FROM history WHERE item_id=?`, newItem).Scan(&n)
	if n != 1 {
		t.Fatalf("history not moved")
	}
	f, _ := st.File(fileID)
	if f.Path != "/m/Heat/Heat.1995.mkv" || f.ItemID != newItem {
		t.Fatalf("file = %+v", f)
	}
}

func TestMoveFileMergesUserData(t *testing.T) {
	st, uid, oldItem, newItem, fileID := movieFixture(t)
	// The target already has newer progress and a lock of its own.
	st.DB().Exec(`INSERT INTO user_data(user_id,item_id,position,last_played,favorite) VALUES(?,?,?,?,0)`, uid, newItem, 900, now()+10)
	st.SetFavorite(uid, oldItem, true)
	st.DB().Exec(`UPDATE items SET meta_locked=1, provider_ids='{"tmdb":"1"}' WHERE id=?`, newItem)
	if err := st.MoveFile(fileID, oldItem, newItem); err != nil {
		t.Fatal(err)
	}
	ud, _ := st.GetUserData(uid, newItem)
	if ud.Position != 900 || !ud.Favorite {
		t.Fatalf("merged user data = %+v, want newer position and the favorite", ud)
	}
	if it, _ := st.Item(newItem); it.ProviderIDs["tmdb"] != "1" {
		t.Fatalf("target's own lock was overwritten: %v", it.ProviderIDs)
	}
}

func TestFailedProbesAreRetriedWithBackoff(t *testing.T) {
	st, _, _, _, fileID := movieFixture(t)
	needs := func() bool {
		t.Helper()
		files, err := st.ProbePage(0, 128)
		if err != nil {
			t.Fatal(err)
		}
		return len(files) == 1
	}
	if !needs() {
		t.Fatal("new file not queued for probing")
	}
	st.SaveProbe(fileID, nil, "i/o timeout")
	if needs() {
		t.Fatal("failed probe retried immediately")
	}
	age := func(secs int64) { st.DB().Exec(`UPDATE files SET probed_at=? WHERE id=?`, now()-secs, fileID) }
	age(3600)
	if !needs() {
		t.Fatal("failed probe not retried after an hour")
	}
	// Second failure: the next try waits two hours.
	st.SaveProbe(fileID, nil, "i/o timeout")
	age(3600)
	if needs() {
		t.Fatal("second retry came too soon")
	}
	age(2 * 3600)
	if !needs() {
		t.Fatal("second retry never came")
	}
	// Many failures: at most weekly.
	st.DB().Exec(`UPDATE files SET probe_attempts=40 WHERE id=?`, fileID)
	age(6 * 24 * 3600)
	if needs() {
		t.Fatal("corrupt file retried more than weekly")
	}
	age(7 * 24 * 3600)
	if !needs() {
		t.Fatal("corrupt file never retried")
	}
	// Success clears the failure.
	st.SaveProbe(fileID, &MediaInfo{Format: "matroska"}, "")
	age(30 * 24 * 3600)
	if needs() {
		t.Fatal("probed file queued again")
	}
}

func TestSaveMetadataIfLosesToManualMatch(t *testing.T) {
	st, _, oldItem, _, _ := movieFixture(t)
	snap, _ := st.Item(oldItem)
	g := GuardOf(snap)
	// A manual match lands while the automatic refresh is busy.
	manual, _ := st.Item(oldItem)
	manual.ProviderIDs = map[string]string{"tmdb": "1", "source": "tmdb"}
	if err := st.SaveMetadata(manual); err != nil {
		t.Fatal(err)
	}
	snap.ProviderIDs = map[string]string{"tmdb": "2", "source": "tmdb"}
	snap.MetaLocked = false
	if ok, err := st.SaveMetadataIf(snap, g); err != nil || ok {
		t.Fatalf("stale automatic save written: ok=%v err=%v", ok, err)
	}
	it, _ := st.Item(oldItem)
	if it.ProviderIDs["tmdb"] != "1" || !it.MetaLocked {
		t.Fatalf("manual match reverted: %+v", it)
	}
	// With an unchanged match the save goes through.
	if ok, err := st.SaveMetadataIf(it, GuardOf(it)); err != nil || !ok {
		t.Fatalf("fresh automatic save refused: ok=%v err=%v", ok, err)
	}
}

func TestOpenAddsLateColumns(t *testing.T) {
	dir := t.TempDir()
	// A database from before probe_attempts existed.
	dsn := (&url.URL{Scheme: "file", Path: filepath.Join(dir, "lex.db")}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE files (id INTEGER PRIMARY KEY, item_id INTEGER NOT NULL, library_id INTEGER NOT NULL,
		path TEXT NOT NULL UNIQUE, size INTEGER NOT NULL, mtime INTEGER NOT NULL, container TEXT NOT NULL DEFAULT '',
		duration REAL NOT NULL DEFAULT 0, bitrate INTEGER NOT NULL DEFAULT 0, width INTEGER NOT NULL DEFAULT 0,
		height INTEGER NOT NULL DEFAULT 0, vcodec TEXT NOT NULL DEFAULT '', acodec TEXT NOT NULL DEFAULT '',
		hdr TEXT NOT NULL DEFAULT '', info TEXT NOT NULL DEFAULT '', probed_at INTEGER NOT NULL DEFAULT 0,
		probe_error TEXT NOT NULL DEFAULT '', added_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // and again, now that it has the column
		st, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ProbePage(0, 128); err != nil {
			t.Fatal(err)
		}
		st.Close()
	}
}

// PruneHistory drops plays older than the retention period and keeps the
// rest; 0 days keeps everything.
func TestPruneHistory(t *testing.T) {
	st := testStore(t)
	day := int64(86400)
	for _, age := range []int64{0, 10, 29, 31, 400} {
		started := now() - age*day
		if err := st.AddHistory(&HistoryEntry{UserID: 1, ItemID: 1, Title: "t", StartedAt: started, EndedAt: started + 60}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int {
		var n int
		st.DB().QueryRow(`SELECT COUNT(*) FROM history`).Scan(&n)
		return n
	}
	for _, days := range []int{0, -5} {
		if n, err := st.PruneHistory(days); err != nil || n != 0 || count() != 5 {
			t.Fatalf("days=%d pruned %d (%v), %d left", days, n, err, count())
		}
	}
	if n, err := st.PruneHistory(365); err != nil || n != 1 || count() != 4 {
		t.Fatalf("365: pruned %d (%v), %d left", n, err, count())
	}
	if n, err := st.PruneHistory(30); err != nil || n != 1 || count() != 3 {
		t.Fatalf("30: pruned %d (%v), %d left", n, err, count())
	}
	var oldest int64
	st.DB().QueryRow(`SELECT MIN(started_at) FROM history`).Scan(&oldest)
	if now()-oldest > 30*day {
		t.Fatal("kept a play older than 30 days")
	}
}

// VideoFiles lists the files Info.Video() and the duration say get seek
// previews, whether or not vcodec names the video codec.
func TestVideoFiles(t *testing.T) {
	st := testStore(t)
	lib, _ := st.CreateLibrary("Movies", "movies", []string{"/m"})
	item, _ := st.InsertItem(&Item{LibraryID: lib.ID, Kind: "movie", Title: "Heat", Path: "/m/Heat"})
	video := []Stream{{Type: "video", Codec: "h264"}, {Type: "audio", Codec: "aac"}}
	files := []struct {
		path, extra string
		info        *MediaInfo
		want        bool
	}{
		{"/m/a.mkv", "", &MediaInfo{Duration: 600, Streams: video}, true},
		{"/m/unnamed.mkv", "", &MediaInfo{Duration: 600, Streams: []Stream{{Type: "audio"}, {Type: "video"}}}, true},
		{"/m/short.mkv", "", &MediaInfo{Duration: 59, Streams: video}, false},
		{"/m/audio.mka", "", &MediaInfo{Duration: 600, Streams: []Stream{{Type: "audio", Codec: "flac"}}}, false},
		{"/m/trailer.mkv", "trailer", &MediaInfo{Duration: 600, Streams: video}, false},
		{"/m/unprobed.mkv", "", nil, false},
	}
	want := map[int64]string{}
	for _, f := range files {
		id, err := st.InsertFile(&File{ItemID: item, LibraryID: lib.ID, Path: f.path, Size: 1, Mtime: 1, Extra: f.extra})
		if err != nil {
			t.Fatal(err)
		}
		if f.info != nil {
			st.SaveProbe(id, f.info, "")
		}
		if f.want {
			want[id] = f.path
		}
	}
	got, err := st.VideoPage(60, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d files, want %v", len(got), want)
	}
	for _, f := range got {
		if want[f.ID] != f.Path || f.Info != nil || f.Duration != 600 {
			t.Errorf("unexpected %+v", f)
		}
	}
}

func TestStartupHistoryReopen(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []*Startup{nil, {Entry: "play", Method: "direct", Frame: 100}, {Entry: "resume", Method: "direct", Frame: 301}, {Entry: "autoplay", Method: "direct", Frame: 800, Estimated: true}, {Entry: "play", Method: "remux", Frame: 500, Interrupted: true}, {Entry: "next", Method: "remux", Frame: 707}} {
		if err := st.AddHistory(&HistoryEntry{UserID: 1, ItemID: 1, StartedAt: now(), Method: "transcode", Startup: sample}); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.History(10, 0)
	if err != nil || len(rows) != 6 || rows[5].Startup != nil || rows[0].Startup.Frame != 707 {
		t.Fatalf("rows %v: %v", rows, err)
	}
	stats, err := st.PlaybackStats(7, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := stats.Startup
	if len(g) != 3 || g[0].Median != 200.5 || g[0].P95 != 301 || g[0].Count != 2 || !g[1].Estimated || g[2].Count != 1 {
		t.Fatalf("groups %+v", g)
	}
}

func TestProbePagesSurviveChangingQueue(t *testing.T) {
	st := testStore(t)
	lib, _ := st.CreateLibrary("Movies", "movies", []string{"/m"})
	item, _ := st.InsertItem(&Item{LibraryID: lib.ID, Kind: "movie", Title: "Film", Path: "/m/film"})
	for _, path := range []string{"/m/a.mkv", "/m/b.mkv", "/m/c.mkv"} {
		if _, err := st.InsertFile(&File{LibraryID: lib.ID, ItemID: item, Path: path}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := st.ProbePage(0, 2)
	if err != nil || len(first) != 2 {
		t.Fatalf("first page %v %v", first, err)
	}
	// A successful write removes a row, while a failed write leaves it pending.
	if err := st.SaveProbe(first[0].ID, &MediaInfo{}, ""); err != nil {
		t.Fatal(err)
	}
	next, err := st.ProbePage(first[1].ID, 2)
	if err != nil || len(next) != 1 || next[0].Path != "/m/a.mkv" {
		t.Fatalf("next page %v %v", next, err)
	}
}
