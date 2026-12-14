package api

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"lex/internal/cache"
	"lex/internal/library"
	"lex/internal/store"
)

// A file ffprobe can't read (damaged or still downloading) is flagged on its
// title's page without the probe error for viewers, stays out of Recently
// Added, and Play explains it without pointing viewers at admin logs.
func TestUnreadableFiles(t *testing.T) {
	s, h := securityServer(t)
	// No ffprobe: every probe fails, as it would on a damaged file.
	s.Scanner = library.NewScanner(s.St, filepath.Join(t.TempDir(), "no-ffprobe"), s.Log)
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	viewer, _ := s.St.CreateUser("viewer", "test-password-123", false)
	adminTok, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	viewerTok, _ := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")
	lib, _ := s.St.CreateLibrary("Movies", "movies", []string{"/m"})
	movie := func(title, probeErr string, info *store.MediaInfo) int64 {
		t.Helper()
		id, err := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: title, Path: "/m/" + title})
		if err != nil {
			t.Fatal(err)
		}
		fid, err := s.St.InsertFile(&store.File{ItemID: id, LibraryID: lib.ID, Path: "/m/" + title + "/" + title + ".mkv", Size: 3 << 20, Mtime: 1})
		if err != nil {
			t.Fatal(err)
		}
		if info != nil {
			s.St.SaveProbe(fid, info, "")
		}
		if probeErr != "" {
			s.St.SaveProbe(fid, nil, probeErr)
		}
		return id
	}
	info := &store.MediaInfo{Format: "matroska,webm", Duration: 600, Streams: []store.Stream{{Index: 0, Type: "video", Codec: "h264", Width: 640, Height: 360}}}
	broken := movie("Broken", "/m/Broken/Broken.mkv: Invalid data found when processing input", nil)
	fine := movie("Fine", "", info)
	// Read once, then a re-probe failed (a share timing out): it still plays
	// from what the first probe found.
	flaky := movie("Flaky", "i/o timeout", info)

	w := adminRequest(t, h, viewerTok, "GET", "/api/home", "")
	var home struct{ Rows []homeRow }
	json.Unmarshal(w.Body.Bytes(), &home)
	var recent []int64
	for _, r := range home.Rows {
		if strings.HasPrefix(r.ID, "lib-") {
			for _, it := range r.Items {
				recent = append(recent, it.ID)
			}
		}
	}
	if len(recent) != 2 || !slices.Contains(recent, fine) || !slices.Contains(recent, flaky) {
		t.Fatalf("recently added = %v, want %d and %d but not the unreadable %d", recent, fine, flaky, broken)
	}

	type fileJSON struct {
		Unreadable bool
		ProbeError string
	}
	files := func(tok string, id int64) []fileJSON {
		t.Helper()
		w := adminRequest(t, h, tok, "GET", "/api/items/"+strconv.FormatInt(id, 10), "")
		var d struct{ Files []fileJSON }
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || w.Code != 200 || len(d.Files) != 1 {
			t.Fatalf("item %d: %d %s", id, w.Code, w.Body)
		}
		return d.Files
	}
	if f := files(viewerTok, broken)[0]; !f.Unreadable || f.ProbeError != "" {
		t.Fatalf("viewer sees %+v, want unreadable without the probe error", f)
	}
	if f := files(adminTok, broken)[0]; !f.Unreadable || !strings.Contains(f.ProbeError, "Invalid data") {
		t.Fatalf("admin sees %+v, want unreadable with the probe error", f)
	}
	if files(viewerTok, flaky)[0].Unreadable || files(viewerTok, fine)[0].Unreadable {
		t.Fatal("a file with media info is flagged unreadable")
	}

	plan := func(tok string) (int, string) {
		w := adminRequest(t, h, tok, "POST", "/api/playback/plan", `{"itemId":`+strconv.FormatInt(broken, 10)+`,"audio":-1,"subtitle":-1}`)
		var res struct{ Error string }
		json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res.Error
	}
	if code, msg := plan(viewerTok); code != 422 || msg != unreadableMsg {
		t.Fatalf("viewer plan: %d %q, want 422 %q", code, msg, unreadableMsg)
	}
	if code, msg := plan(adminTok); code != 422 || !strings.HasPrefix(msg, unreadableMsg+": ") || strings.Contains(msg, "admin logs") {
		t.Fatalf("admin plan: %d %q, want the reason with the probe error", code, msg)
	}
}
