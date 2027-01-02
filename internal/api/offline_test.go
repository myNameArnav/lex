package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"lex/internal/store"
)

func TestOfflineProgress(t *testing.T) {
	f := newAccessFixture(t)
	admin, err := f.s.St.TokenUser(f.admin)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	at := func(ago, pos float64, played bool, reset int64) {
		t.Helper()
		if _, err := f.s.St.DB().Exec(`INSERT INTO user_data(user_id,item_id,position,played,play_count,last_played,reset_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(user_id,item_id) DO UPDATE SET position=excluded.position,played=excluded.played,play_count=excluded.play_count,last_played=excluded.last_played,reset_at=excluded.reset_at`,
			admin.ID, familyMovie, pos, played, map[bool]int{true: 1}[played], now-int64(ago), reset); err != nil {
			t.Fatal(err)
		}
	}
	// The file is 30 minutes long.
	send := func(pos, watched, ago float64) bool {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"fileId": f.familyMovieFile, "position": pos, "watched": watched, "ago": ago})
		code, body := f.do(t, f.admin, "POST", "/api/items/"+strconv.Itoa(familyMovie)+"/offline", string(b))
		if code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		var r struct{ Applied bool }
		json.Unmarshal([]byte(body), &r)
		return r.Applied
	}
	is := func(pos float64, played bool, plays int) {
		t.Helper()
		ud, err := f.s.St.GetUserData(admin.ID, familyMovie)
		if err != nil || ud.Position != pos || ud.Played != played || ud.PlayCount != plays {
			t.Fatalf("%+v (%v), want position %v, played %v, %d plays", ud, err, pos, played, plays)
		}
	}

	// Never watched here.
	if !send(600, 590, 3600) {
		t.Error("first progress refused")
	}
	is(600, false, 0)
	if ud, _ := f.s.St.GetUserData(admin.ID, familyMovie); ud.LastPlayed < now-3602 || ud.LastPlayed > now-3595 {
		t.Errorf("watched at %d, want an hour before %d", ud.LastPlayed, now)
	}
	// Another device got further since.
	at(1800, 900, false, 0)
	if send(700, 100, 3600) {
		t.Error("older progress replaced newer progress")
	}
	is(900, false, 0)
	// This one is newer, also when it's further back.
	if !send(700, 100, 60) {
		t.Error("newer progress refused")
	}
	is(700, false, 0)
	// Past the end, but hardly watched: no further than the end.
	if !send(9000, 5, 50) {
		t.Error("a position past the end refused")
	}
	is(1800, false, 0)
	// To the end. The same report again is no second play.
	if !send(1790, 1000, 30) {
		t.Error("the end refused")
	}
	is(0, true, 1)
	if send(1790, 1000, 29) {
		t.Error("counted twice")
	}
	is(0, true, 1)
	// A phone that is online reports as it plays. A pause right after counts,
	// and so does the end right after that.
	at(1800, 0, false, 0)
	if !send(1500, 900, 20) || !send(1503, 903, 17) {
		t.Error("a report soon after another refused")
	}
	is(1503, false, 0)
	if !send(1790, 1190, 15) {
		t.Error("the end right after a pause refused")
	}
	is(0, true, 1)
	// Scrubbed to the end: not watched, but where they are.
	at(1800, 100, false, 0)
	if !send(1790, 5, 60) {
		t.Error("refused")
	}
	is(1790, false, 0)
	// Too early to keep.
	at(1800, 100, false, 0)
	if send(10, 10, 60) {
		t.Error("kept the first seconds")
	}
	is(100, false, 0)
	// Marked as not watched by hand since.
	at(7200, 0, false, now-600)
	if send(1790, 1000, 3600) {
		t.Error("watched again, though it was set back since")
	}
	is(0, false, 0)

	for _, bad := range []string{`{"position":-1}`, `{"position":100,"ago":-5}`, `{`} {
		if code, _ := f.do(t, f.admin, "POST", "/api/items/"+strconv.Itoa(familyMovie)+"/offline", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := f.do(t, f.admin, "POST", "/api/items/"+strconv.Itoa(familyShow)+"/offline", `{"position":100}`); code != 400 {
		t.Errorf("a show: %d", code)
	}
}

// Setting a title back by hand is noted, for SaveOffline.
func TestSetBackCountsAgainstOffline(t *testing.T) {
	f := newAccessFixture(t)
	admin, _ := f.s.St.TokenUser(f.admin)
	hourAgo := time.Now().Unix() - 3600
	for name, back := range map[string]func(*store.Store) error{
		"not watched":                    func(s *store.Store) error { return s.MarkTreePlayed(admin.ID, familyMovie, false, 0) },
		"removed from Continue Watching": func(s *store.Store) error { return s.ClearProgress(admin.ID, familyMovie) },
	} {
		f.s.St.DB().Exec(`DELETE FROM user_data`)
		if ok, err := f.s.St.SaveOffline(admin.ID, familyMovie, 500, false, hourAgo-3600); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if err := back(f.s.St); err != nil {
			t.Fatal(err)
		}
		if ok, err := f.s.St.SaveOffline(admin.ID, familyMovie, 600, false, hourAgo); ok || err != nil {
			t.Errorf("%s: %v %v", name, ok, err)
		}
	}
}

// A download that goes on joins only what belongs to the same file.
func TestDownloadResumesSameFileOnly(t *testing.T) {
	f := newAccessFixture(t)
	get := func(ifRange string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://lex.test/api/files/"+strconv.FormatInt(f.privateMovieFile, 10)+"/download/a.mp4", nil)
		r.Header.Set("X-Lex-Token", f.all)
		r.Header.Set("Range", "bytes=4-")
		r.Header.Set("If-Range", ifRange)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	tag := get(`"x"`).Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag")
	}
	if w := get(tag); w.Code != http.StatusPartialContent || w.Body.String() != "really a video" {
		t.Errorf("same file: %d %q", w.Code, w.Body)
	}
	if _, err := f.s.St.DB().Exec(`UPDATE files SET mtime=mtime+1 WHERE id=?`, f.privateMovieFile); err != nil {
		t.Fatal(err)
	}
	if w := get(tag); w.Code != 200 || w.Body.String() != "not really a video" {
		t.Errorf("replaced file: %d %q", w.Code, w.Body)
	}
}

func TestServerIDStays(t *testing.T) {
	f := newAccessFixture(t)
	id := f.s.St.ServerID()
	if len(id) != 16 || f.s.St.ServerID() != id {
		t.Errorf("%q, then %q", id, f.s.St.ServerID())
	}
}
