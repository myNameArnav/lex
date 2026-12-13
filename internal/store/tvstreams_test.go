package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func testStreams(n int) []TVStream {
	out := make([]TVStream, n)
	for i := range out {
		out[i] = TVStream{ID: fmt.Sprintf("s%03d", i), Name: fmt.Sprintf("Channel %d", i), URL: fmt.Sprintf("https://cdn.example.net/live/%d/master.m3u8", i),
			Headers: []TVHeader{{Name: "X-Token", Value: "t"}}}
	}
	return out
}

func streamIDs(sts []TVStream) []string {
	var out []string
	for _, st := range sts {
		out = append(out, st.ID)
	}
	return out
}

// atVersion3 leaves dir's database as migration 3 left it, with the given
// config JSON (streams inside it, no tv_streams table).
func atVersion3(t *testing.T, dir, config string) {
	t.Helper()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	db := rawDB(t, dir)
	execAll(t, db, `DROP TABLE tv_streams`)
	if _, err := db.Exec(`UPDATE kv SET value=? WHERE key='config'`, config); err != nil {
		t.Fatal(err)
	}
	setUserVersion(t, db, 3)
	db.Close()
}

func rawConfig(t *testing.T, st *Store) map[string]json.RawMessage {
	t.Helper()
	raw, err := st.getKV("config")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMigrateMovesTVStreams(t *testing.T) {
	dir := t.TempDir()
	streams := testStreams(3)
	old := map[string]any{"liveTv": true, "radarrUrl": "http://radarr.lan:7878", "ffmpegNice": 3, "tvStreams": streams,
		"tvOrder": []string{"stream-s002", "stream-s000", "stream-s001"}, "tvHidden": []string{"stream-s001"}}
	atVersion3(t, dir, jsonString(old))

	for open := range 2 {
		st, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if v := userVersion(t, st.DB()); v != len(migrations) {
			t.Fatalf("user_version = %d", v)
		}
		c := st.Config()
		if !sameStreams(c.TVStreams, streams) {
			t.Fatalf("open %d: streams %+v", open, c.TVStreams)
		}
		if !c.LiveTV || c.RadarrURL != "http://radarr.lan:7878" || c.FFmpegNice != 3 || !slices.Equal(c.TVOrder, []string{"stream-s002", "stream-s000", "stream-s001"}) || !slices.Equal(c.TVHidden, []string{"stream-s001"}) {
			t.Fatalf("open %d: other settings changed: %+v", open, c)
		}
		if _, ok := rawConfig(t, st)["tvStreams"]; ok {
			t.Fatalf("open %d: config row still holds tvStreams", open)
		}
		st.Close()
		// Run the migration again over the moved database: nothing changes.
		db := rawDB(t, dir)
		setUserVersion(t, db, 3)
		db.Close()
	}
}

func TestMigrateTVStreamsWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	atVersion3(t, dir, `{"liveTv":false}`)
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if c := st.Config(); len(c.TVStreams) != 0 {
		t.Fatalf("streams %+v", c.TVStreams)
	}
}

// writeLog counts writes to tv_streams.
func writeLog(t *testing.T, st *Store) func() (ins, upd, del int) {
	t.Helper()
	execAll(t, st.DB(),
		`CREATE TEMP TABLE tv_writes(op TEXT)`,
		`CREATE TEMP TRIGGER tv_ins AFTER INSERT ON main.tv_streams BEGIN INSERT INTO tv_writes VALUES('ins'); END`,
		`CREATE TEMP TRIGGER tv_upd AFTER UPDATE ON main.tv_streams BEGIN INSERT INTO tv_writes VALUES('upd'); END`,
		`CREATE TEMP TRIGGER tv_del AFTER DELETE ON main.tv_streams BEGIN INSERT INTO tv_writes VALUES('del'); END`)
	return func() (ins, upd, del int) {
		st.DB().QueryRow(`SELECT COUNT(*) FILTER (WHERE op='ins'), COUNT(*) FILTER (WHERE op='upd'), COUNT(*) FILTER (WHERE op='del') FROM tv_writes`).Scan(&ins, &upd, &del)
		st.DB().Exec(`DELETE FROM tv_writes`)
		return
	}
}

func TestSaveConfigWritesOnlyChangedStreams(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// One connection, so the temp triggers see every write.
	st.DB().SetMaxOpenConns(1)
	writes := writeLog(t, st)
	edit := func(f func(c *Config)) {
		t.Helper()
		if _, err := st.UpdateConfig(func(c *Config) error { f(c); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, ins, upd, del int) {
		t.Helper()
		if i, u, d := writes(); i != ins || u != upd || d != del {
			t.Errorf("%s: %d inserts, %d updates, %d deletes; want %d, %d, %d", what, i, u, d, ins, upd, del)
		}
	}

	edit(func(c *Config) { c.TVStreams = testStreams(50) })
	check("add 50", 50, 0, 0)
	edit(func(c *Config) { c.FFmpegNice = 7; c.TVOrder = []string{"stream-s048"} })
	check("settings save", 0, 0, 0)
	edit(func(c *Config) {
		c.TVStreams = append(c.TVStreams, TVStream{ID: "new", Name: "New", URL: "https://cdn.example.net/new.m3u8"})
	})
	check("add one", 1, 0, 0)
	edit(func(c *Config) { c.TVStreams[10].Name = "Renamed" })
	check("rename one", 0, 1, 0)
	edit(func(c *Config) { c.TVStreams = slices.Delete(c.TVStreams, 49, 50) })
	check("delete one", 0, 1, 1) // "new" moves up a place
	raw, _ := st.getKV("config")
	if strings.Contains(raw, "cdn.example.net") || len(raw) > 4000 {
		t.Errorf("config row holds streams (%d bytes)", len(raw))
	}
	want := st.Config().TVStreams
	st.Close()

	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := st.Config()
	if !sameStreams(c.TVStreams, want) || c.TVStreams[10].Name != "Renamed" || c.TVStreams[49].ID != "new" || c.FFmpegNice != 7 || !slices.Equal(c.TVOrder, []string{"stream-s048"}) {
		t.Fatalf("after reopen: %v, order %v", streamIDs(c.TVStreams), c.TVOrder)
	}
}

// A stream the server wouldn't use (here, not a web address) is dropped
// from the table when the config loads, as normalize drops it.
func TestLoadDropsBadStoredStream(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateConfig(func(c *Config) error { c.TVStreams = testStreams(2); return nil }); err != nil {
		t.Fatal(err)
	}
	execAll(t, st.DB(), `INSERT INTO tv_streams(id,pos,data) VALUES('bad',1,'{"id":"bad","name":"Bad","url":"file:///etc/passwd"}')`)
	st.Close()
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ids := streamIDs(st.Config().TVStreams); !slices.Equal(ids, []string{"s000", "s001"}) {
		t.Fatalf("streams %v", ids)
	}
	var n int
	st.DB().QueryRow(`SELECT COUNT(*) FROM tv_streams WHERE id='bad'`).Scan(&n)
	if n != 0 {
		t.Fatal("bad stream still stored")
	}
}
