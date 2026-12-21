package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"lex/internal/store"
)

// adminRequest sends an authenticated same-origin JSON request.
func adminRequest(t testing.TB, h http.Handler, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://lex.test"+path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
	r.Header.Set("Origin", "http://lex.test")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func errMessage(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Error string }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding %q: %v", w.Body.String(), err)
	}
	return body.Error
}

func TestAdminCannotChangeOwnRole(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.St.CreateUser("other", "test-password-123", true)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")

	w := adminRequest(t, h, token, "PUT", "/api/admin/users/"+itoa(admin.ID), `{"isAdmin":false}`)
	if w.Code != 400 || !strings.Contains(errMessage(t, w), "own role") {
		t.Fatalf("self-demotion: %d %s", w.Code, w.Body.String())
	}
	if u, _ := s.St.User(admin.ID); !u.IsAdmin {
		t.Fatal("self-demotion went through")
	}
	// A password change on your own row is still fine.
	if w := adminRequest(t, h, token, "PUT", "/api/admin/users/"+itoa(admin.ID), `{"password":"another-password-1"}`); w.Code != 200 {
		t.Fatalf("own password: %d %s", w.Code, w.Body.String())
	}
	token, _ = s.St.CreateToken(admin.ID, "Test", "127.0.0.1") // the password change signed us out
	// Demoting someone else works.
	if w := adminRequest(t, h, token, "PUT", "/api/admin/users/"+itoa(other.ID), `{"isAdmin":false}`); w.Code != 200 {
		t.Fatalf("demote other: %d %s", w.Code, w.Body.String())
	}
	if u, _ := s.St.User(other.ID); u.IsAdmin {
		t.Fatal("other admin was not demoted")
	}
}

func TestLibraryFolderValidation(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	root := t.TempDir()
	dir := func(name string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	movies, sub, shows := dir("movies"), dir("movies/Copper Sky (2019)"), dir("shows")
	lib, err := s.St.CreateLibrary("Movies", "movies", []string{movies})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.St.CreateLibrary("Shows", "shows", []string{shows})
	if err != nil {
		t.Fatal(err)
	}
	body := func(name, kind string, paths ...string) string {
		b, _ := json.Marshal(map[string]any{"name": name, "kind": kind, "paths": paths})
		return string(b)
	}
	for _, tc := range []struct {
		name, method, path, body, want string
	}{
		{"same folder as another library", "POST", "/api/admin/libraries", body("Copy", "movies", movies), "already in library \"Movies\""},
		{"same folder, trailing slash", "POST", "/api/admin/libraries", body("Copy", "movies", movies+"/"), "already in library"},
		{"parent and child together", "POST", "/api/admin/libraries", body("Both", "movies", movies, sub), "is inside"},
		{"child and parent together", "POST", "/api/admin/libraries", body("Both", "movies", sub, movies), "is inside"},
		{"listed twice", "POST", "/api/admin/libraries", body("Twice", "shows", shows+"/", shows), "listed twice"},
		{"no folders", "POST", "/api/admin/libraries", body("Empty", "movies"), "at least one folder"},
		{"blank name", "POST", "/api/admin/libraries", body("  ", "movies", sub), "enter a name"},
		{"bad kind", "POST", "/api/admin/libraries", body("X", "music", sub), "type must be"},
		{"edit onto another library's folder", "PUT", "/api/admin/libraries/" + itoa(other.ID), body("Shows", "shows", shows, movies), "already in library \"Movies\""},
		{"edit adds a sub-folder", "PUT", "/api/admin/libraries/" + itoa(lib.ID), body("Movies", "movies", movies, sub), "is inside"},
		{"name already used", "POST", "/api/admin/libraries", body(" movies ", "movies", sub), "already a library called \"Movies\""},
		{"edit to another library's name", "PUT", "/api/admin/libraries/" + itoa(other.ID), body("MOVIES", "shows", shows), "already a library called"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := adminRequest(t, h, token, tc.method, tc.path, tc.body)
			if w.Code != 400 || !strings.Contains(errMessage(t, w), tc.want) {
				t.Fatalf("got %d %s, want 400 containing %q", w.Code, w.Body.String(), tc.want)
			}
		})
	}
	libs, err := s.St.Libraries()
	if err != nil || len(libs) != 2 {
		t.Fatalf("libraries changed: %v %v", libs, err)
	}
	for _, l := range libs {
		if len(l.Paths) != 1 {
			t.Fatalf("library %q paths changed: %v", l.Name, l.Paths)
		}
	}
}

func TestCheckLibraryPathsAllows(t *testing.T) {
	libs := []store.Library{{ID: 1, Name: "Movies", Paths: []string{"/media/movies"}}, {ID: 2, Name: "Root", Paths: []string{"/"}}}
	for _, tc := range []struct {
		paths []string
		self  int64
	}{
		{[]string{"/media/movies"}, 1},                      // editing keeps its own folder
		{[]string{"/media/movies/Copper Sky (2019)"}, 0},    // nesting across libraries is allowed
		{[]string{"/media"}, 0},                             // so is a parent of another library's folder
		{[]string{"/media/movies-4k", "/media/movies2"}, 0}, // a shared prefix isn't nesting
		{[]string{"/media/shows", "/srv/shows"}, 0},         // unrelated folders
		{[]string{"/media/movies", "/media/movies-old"}, 1}, // sibling with a common prefix
		{[]string{"/data"}, 2},                              // the root library edits itself
	} {
		if err := checkLibraryPaths(tc.paths, libs, tc.self); err != nil {
			t.Errorf("%v (self %d): %v", tc.paths, tc.self, err)
		}
	}
	if err := checkLibraryPaths([]string{"/", "/media"}, nil, 0); err == nil {
		t.Error("/ together with /media was allowed")
	}
}

func TestOverlapsOther(t *testing.T) {
	libs := []store.Library{{ID: 1, Paths: []string{"/media/movies"}}, {ID: 2, Paths: []string{"/media/movies/Kids"}}, {ID: 3, Paths: []string{"/media/shows"}}}
	for _, tc := range []struct {
		paths []string
		self  int64
		want  bool
	}{
		{[]string{"/media/movies"}, 1, true},       // encloses Kids
		{[]string{"/media/movies/Kids/"}, 2, true}, // inside Movies
		{[]string{"/media/shows"}, 3, false},
		{[]string{"/media/movies-old"}, 0, false}, // a shared prefix isn't nesting
	} {
		if got := overlapsOther(tc.paths, libs, tc.self); got != tc.want {
			t.Errorf("%v (self %d) = %v, want %v", tc.paths, tc.self, got, tc.want)
		}
	}
}

func TestBrowseFSErrorsAreReadable(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	dir := t.TempDir()
	file := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		filepath.Join(dir, "missing"): "There's no folder at",
		file:                          "is a file, not a folder",
	} {
		w := adminRequest(t, h, token, "GET", "/api/admin/fs?path="+url.QueryEscape(p), "")
		if w.Code != 400 || !strings.Contains(errMessage(t, w), want) {
			t.Errorf("%s: %d %s, want %q", p, w.Code, w.Body.String(), want)
		}
	}
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func TestDevicesMarkCurrentSession(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := s.St.CreateToken(admin.ID, "Firefox on macOS", "127.0.0.1")
	other, _ := s.St.CreateToken(admin.ID, "Safari on iPhone", "127.0.0.2")

	w := adminRequest(t, h, mine, "GET", "/api/admin/devices", "")
	if w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var devs []store.TokenInfo
	if err := json.Unmarshal(w.Body.Bytes(), &devs); err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("got %d devices", len(devs))
	}
	for _, d := range devs {
		if want := d.Prefix == store.DeviceID(mine); d.Current != want {
			t.Fatalf("%s (%s): current=%v, want %v", d.Client, d.Prefix, d.Current, want)
		}
		if d.Prefix == store.DeviceID(other) && d.Current {
			t.Fatal("another session was marked current")
		}
	}
}

// Devices are signed out by the id the list shows, not by a token prefix.
func TestDeleteDeviceByID(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	mine, _ := s.St.CreateToken(admin.ID, "Firefox on macOS", "127.0.0.1")
	other, _ := s.St.CreateToken(admin.ID, "Safari on iPhone", "127.0.0.2")
	if w := adminRequest(t, h, mine, "DELETE", "/api/admin/devices/"+other[:8], ""); w.Code != 400 {
		t.Fatalf("token prefix: %d %s", w.Code, w.Body.String())
	}
	if w := adminRequest(t, h, mine, "DELETE", "/api/admin/devices/"+store.DeviceID(other), ""); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if _, err := s.St.TokenUser(other); err == nil {
		t.Fatal("device still signed in")
	}
	if _, err := s.St.TokenUser(mine); err != nil {
		t.Fatalf("own session signed out: %v", err)
	}
}

// History retention goes through the settings API like the others.
func TestHistoryRetentionRoundTrip(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	for _, c := range []struct{ in, want int }{{0, 0}, {90, 90}, {-3, 0}} {
		w := adminRequest(t, h, token, "PUT", "/api/admin/config", `{"historyRetentionDays":`+strconv.Itoa(c.in)+`}`)
		var got store.Config
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body.String())
		}
		if got.HistoryRetentionDays != c.want || s.St.Config().HistoryRetentionDays != c.want {
			t.Fatalf("sent %d, got %d", c.in, got.HistoryRetentionDays)
		}
	}
}

// "Remux in the browser" goes through the settings API like the others.
func TestClientRemuxSettingRoundTrip(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	get := func() store.Config {
		t.Helper()
		w := adminRequest(t, h, token, "GET", "/api/admin/config", "")
		var c store.Config
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatalf("config: %d %s", w.Code, w.Body.String())
		}
		return c
	}
	if !get().ClientRemux {
		t.Fatal("off by default")
	}
	for _, on := range []bool{false, true} {
		if w := adminRequest(t, h, token, "PUT", "/api/admin/config", `{"clientRemux":`+strconv.FormatBool(on)+`}`); w.Code != 200 {
			t.Fatalf("save: %d %s", w.Code, w.Body.String())
		}
		if c := get(); c.ClientRemux != on || !c.ClientAudio {
			t.Fatalf("clientRemux=%v clientAudio=%v, want %v and untouched", c.ClientRemux, c.ClientAudio, on)
		}
	}
}

// The dashboard's drill-downs list unmatched titles (with the folder or file
// they were parsed from) and unreadable files (with the probe error), admins only.
func TestUnmatchedAndUnreadableLists(t *testing.T) {
	s, h := securityServer(t)
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	user, _ := s.St.CreateUser("bob", "test-password-123", false)
	for _, q := range []string{
		`INSERT INTO libraries(id,name,kind,paths,created_at) VALUES(1,'Movies','movies','[]',0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(1,1,'movie','Dune','dune','/m/Dune (2021)',1,0,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(2,1,'movie','Blde Runer','blde runer','/m/Blde Runer (1982)',2,0,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(3,1,'movie','Home Video','home video','/m/Home Video',3,0,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(4,1,'movie','Pending','pending','/m/Pending',0,0,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(1,1,1,'/m/Dune (2021)/dune.mkv',1,1,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at,probe_error,probed_at,probe_attempts) VALUES(2,2,1,'/m/Blde Runer (1982)/br.mkv',5,1,0,'Invalid data found when processing input',100,3)`,
		// Titles named by their file carry the scanner's grouping key as their
		// path: a movie loose in the root, one of several in a shared folder,
		// and a show built from loose episode files. A real folder with "#" in
		// its name stays a folder.
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(5,1,'movie','Loose','loose','/m#loose0',2,0,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(5,5,1,'/m/Loose.webm',1,1,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(6,1,'movie','Mixed','mixed','/m/Extras#mixed2001',2,0,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(6,6,1,'/m/Extras/Mixed 2001.mkv',1,1,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(7,1,'show','Nshow','nshow','/m#nshow',2,0,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,show_id,season,episode,meta_status,added_at,updated_at) VALUES(8,1,'episode','Pilot','pilot','/m#nshow|S1E2',7,1,2,0,0,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,show_id,season,episode,meta_status,added_at,updated_at) VALUES(9,1,'episode','Two','two','/m#nshow|S1E1',7,1,1,0,0,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(8,8,1,'/m/Nshow S01E02.mkv',1,1,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(9,9,1,'/m/Nshow S01E01.mkv',1,1,0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,path,meta_status,added_at,updated_at) VALUES(10,1,'movie','Fan','fan','/m/#1 Fan (2020)',2,0,0)`,
		`INSERT INTO files(id,item_id,library_id,path,size,mtime,added_at) VALUES(10,10,1,'/m/#1 Fan (2020)/fan.mkv',1,1,0)`,
	} {
		if _, err := s.St.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	tok, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	userTok, _ := s.St.CreateToken(user.ID, "Test", "127.0.0.1")

	w := adminRequest(t, h, tok, "GET", "/api/admin/stats/library/unmatched", "")
	var un []store.UnmatchedTitle
	if err := json.Unmarshal(w.Body.Bytes(), &un); err != nil || w.Code != 200 {
		t.Fatalf("unmatched: %d %s", w.Code, w.Body)
	}
	want := map[int64]string{
		2:  "Blde Runer (1982)",
		3:  "Home Video",
		5:  "Loose.webm",
		6:  "Mixed 2001.mkv",
		7:  "Nshow S01E01.mkv",
		10: "#1 Fan (2020)",
	}
	if len(un) != len(want) || un[0].ItemID != 2 || un[0].Library != "Movies" {
		t.Fatalf("unmatched = %+v, want items 2, 3, 5, 6, 7 and 10", un)
	}
	for _, u := range un {
		if u.Path != want[u.ItemID] {
			t.Errorf("item %d path = %q, want %q", u.ItemID, u.Path, want[u.ItemID])
		}
	}

	w = adminRequest(t, h, tok, "GET", "/api/admin/stats/library/unreadable", "")
	var bad []store.UnreadableFile
	if err := json.Unmarshal(w.Body.Bytes(), &bad); err != nil || w.Code != 200 {
		t.Fatalf("unreadable: %d %s", w.Code, w.Body)
	}
	if len(bad) != 1 || bad[0].FileID != 2 || bad[0].ItemID != 2 || bad[0].Attempts != 3 || !strings.Contains(bad[0].Error, "Invalid data") {
		t.Fatalf("unreadable = %+v", bad)
	}

	for _, p := range []string{"/api/admin/stats/library/unmatched", "/api/admin/stats/library/unreadable"} {
		if w := adminRequest(t, h, userTok, "GET", p, ""); w.Code != 403 {
			t.Fatalf("%s as user: %d", p, w.Code)
		}
	}
	if w := adminRequest(t, h, userTok, "POST", "/api/admin/files/2/probe", ""); w.Code != 403 {
		t.Fatalf("probe as user: %d", w.Code)
	}
	if w := adminRequest(t, h, tok, "POST", "/api/admin/files/99/probe", ""); w.Code != 404 {
		t.Fatalf("probe missing file: %d %s", w.Code, w.Body)
	}
}

// A regular user sees and signs out only their own devices.
func TestMyDevices(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := s.St.CreateUser("bob", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _ := s.St.CreateToken(admin.ID, "Firefox on macOS", "127.0.0.1")
	mine, _ := s.St.CreateToken(bob.ID, "Chrome on Android", "127.0.0.2")
	tv, _ := s.St.CreateToken(bob.ID, "Lex on TV", "127.0.0.3")
	laptop, _ := s.St.CreateToken(bob.ID, "Safari on macOS", "127.0.0.4")

	w := adminRequest(t, h, mine, "GET", "/api/me/devices", "")
	if w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	var devs []store.TokenInfo
	if err := json.Unmarshal(w.Body.Bytes(), &devs); err != nil {
		t.Fatal(err)
	}
	if len(devs) != 3 {
		t.Fatalf("got %d devices, want bob's 3", len(devs))
	}
	for _, d := range devs {
		if d.UserID != bob.ID {
			t.Fatalf("listed another user's device: %+v", d)
		}
		if want := d.Prefix == store.DeviceID(mine); d.Current != want {
			t.Fatalf("%s: current=%v, want %v", d.Client, d.Current, want)
		}
	}
	// The admin route stays admin-only.
	if w := adminRequest(t, h, mine, "GET", "/api/admin/devices", ""); w.Code != 403 {
		t.Fatalf("admin devices as user: %d", w.Code)
	}
	// Someone else's device is "not found", and stays signed in.
	if w := adminRequest(t, h, mine, "DELETE", "/api/me/devices/"+store.DeviceID(adminTok), ""); w.Code != 404 {
		t.Fatalf("delete other user's device: %d %s", w.Code, w.Body.String())
	}
	if _, err := s.St.TokenUser(adminTok); err != nil {
		t.Fatal("admin was signed out by another user")
	}
	if w := adminRequest(t, h, mine, "DELETE", "/api/me/devices/"+store.DeviceID(tv), ""); w.Code != 200 {
		t.Fatalf("delete own device: %d %s", w.Code, w.Body.String())
	}
	if _, err := s.St.TokenUser(tv); err == nil {
		t.Fatal("TV still signed in")
	}
	// Sign out everywhere else keeps this session and the admin's.
	if w := adminRequest(t, h, mine, "DELETE", "/api/me/devices", ""); w.Code != 200 {
		t.Fatalf("sign out others: %d %s", w.Code, w.Body.String())
	}
	if _, err := s.St.TokenUser(laptop); err == nil {
		t.Fatal("laptop still signed in")
	}
	if _, err := s.St.TokenUser(mine); err != nil {
		t.Fatal("this session was signed out")
	}
	if _, err := s.St.TokenUser(adminTok); err != nil {
		t.Fatal("another user's session was signed out")
	}
}

func TestAdminRestart(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	s.Restart = make(chan struct{})
	const path = "/api/admin/restart"
	checkReady := func(want bool) {
		t.Helper()
		w := adminRequest(t, h, token, "GET", path, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"ready":`+strconv.FormatBool(want)) {
			t.Fatalf("ready=%v: %d %s", want, w.Code, w.Body.String())
		}
	}
	checkReady(true)
	for i := 0; i < 2; i++ {
		if w := adminRequest(t, h, token, "POST", path, "{}"); w.Code != 200 {
			t.Fatalf("restart: %d %s", w.Code, w.Body.String())
		}
		checkReady(false)
	}
}

func TestAdminUpdate(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	const path = "/api/admin/update"
	const body = `{"tag":"v99.0.0"}`
	s.Updates.Latest = func() (string, error) { return "v99.0.0", nil }
	started := make(chan string, 1)
	stop := make(chan struct{})
	defer close(stop)
	s.Updates.Install = func(tag string) error { started <- tag; <-stop; return os.ErrInvalid }
	post := func(url, data string, want int) {
		t.Helper()
		if w := adminRequest(t, h, token, "POST", url, data); w.Code != want {
			t.Fatalf("%s: got %d %s, want %d", url, w.Code, w.Body.String(), want)
		}
	}
	post(path, body, 409)
	post(path+"/check", "{}", 200)
	post(path, body, 409)
	s.Updates.Mode = func() string { return "enabled" }
	post(path, `{"tag":"v99.0.1"}`, 409)
	post(path, body, 200)
	select {
	case tag := <-started:
		if tag != "v99.0.0" {
			t.Fatal(tag)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("update never reached the installer")
	}
	post(path, body, 409)
	post("/api/admin/restart", "{}", 409)
}
