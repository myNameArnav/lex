package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lex/internal/cache"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/trickplay"
)

// A plan that needs a transcode while the slots are held for other viewers
// waits instead of failing at the stream: it opens no session, and only an
// admin learns who holds the slots (with the session to stop).
func TestPlanWaitsForTranscodeSlot(t *testing.T) {
	dir := t.TempDir()
	s, h := securityServer(t)
	s.DataDir = dir
	s.Sess = stream.NewManager(s.St, s.Log)
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	s.HLS = stream.NewHLS(filepath.Join(dir, "hls"), "ffmpeg", s.Log)
	s.Trick = trickplay.New(s.St, s.Log, "ffmpeg", filepath.Join(dir, "trickplay"))
	s.Subs = stream.NewSubs(filepath.Join(dir, "subs"), "ffmpeg", "ffprobe", s.Log)
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	viewer, _ := s.St.CreateUser("viewer", "test-password-123", false)
	adminTok, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	viewerTok, _ := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")
	lib, _ := s.St.CreateLibrary("Movies", "movies", []string{dir})
	itemID, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Old", Year: 1999, Path: dir})
	p := filepath.Join(dir, "Old (1999).avi")
	os.WriteFile(p, []byte("x"), 0o644)
	fid, _ := s.St.InsertFile(&store.File{ItemID: itemID, LibraryID: lib.ID, Path: p, Size: 1, Mtime: 1})
	s.St.SaveProbe(fid, &store.MediaInfo{Format: "avi", Duration: 600, Bitrate: 1_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "mpeg4", Width: 640, Height: 480, Default: true},
		{Index: 1, Type: "audio", Codec: "mp3", Channels: 2, Default: true},
	}}, "")

	// bob is converting something else; holding the only slot (limit 1).
	if _, err := s.Sess.Open(&stream.Session{ID: "bobs", UserID: 99, UserName: "bob", Title: "Some Film", Method: "transcode"}); err != nil {
		t.Fatal(err)
	}
	s.Sess.Slots.Acquire("mse:bobs:1", 1)

	type planRes struct {
		Plan *struct {
			Method    string
			SessionID string
		}
		Wait *slotsView
	}
	plan := func(tok, sid string) planRes {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"itemId": itemID, "audio": -1, "subtitle": -1, "sessionId": sid,
			"caps": map[string]any{"mse": true, "direct": map[string]bool{"mp4": true}, "video": map[string]bool{"h264": true},
				"nativeVideo": map[string]bool{"h264": true}, "audio": map[string]bool{"aac": true}}})
		w := adminRequest(t, h, tok, "POST", "/api/playback/plan", string(body))
		var res planRes
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != 200 || res.Plan == nil || res.Plan.Method != "transcode" {
			t.Fatalf("plan: %d %s", w.Code, w.Body)
		}
		return res
	}

	res := plan(viewerTok, "")
	if res.Wait == nil || res.Wait.Free || res.Wait.Used != 1 || res.Wait.Limit != 1 || len(res.Wait.Holders) != 0 {
		t.Fatalf("viewer wait = %+v, want busy with no holders shown", res.Wait)
	}
	if s.Sess.Get(res.Plan.SessionID) != nil {
		t.Fatal("a waiting plan opened its session")
	}
	slots := func(tok, sid string) slotsView {
		t.Helper()
		w := adminRequest(t, h, tok, "GET", "/api/playback/slots?session="+sid, "")
		var v slotsView
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
			t.Fatalf("slots: %d %s", w.Code, w.Body)
		}
		return v
	}
	if v := slots(viewerTok, res.Plan.SessionID); v.Free || len(v.Holders) != 0 {
		t.Fatalf("viewer slots = %+v", v)
	}

	// An admin sees who holds the slots: bob's session (to stop) and a Live
	// TV channel being converted for its viewers.
	s.Sess.Slots.Acquire("live-x1y2z3", 2)
	res = plan(adminTok, "")
	if res.Wait == nil || len(res.Wait.Holders) != 2 {
		t.Fatalf("admin wait = %+v", res.Wait)
	}
	if hd := res.Wait.Holders[0]; hd.Title != "Live TV channel" || hd.SessionID != "" {
		t.Fatalf("holder 0 = %+v, want the Live TV channel", hd)
	}
	if hd := res.Wait.Holders[1]; hd != (slotHolder{SessionID: "bobs", User: "bob", Title: "Some Film"}) {
		t.Fatalf("holder 1 = %+v, want bob's session", hd)
	}
	s.Sess.Slots.Release("live-x1y2z3")

	// The slot frees: the same session plans and opens.
	s.Sess.Slots.Release("mse:bobs:1")
	if v := slots(viewerTok, "anything"); !v.Free || v.Used != 0 {
		t.Fatalf("slots after release = %+v", v)
	}
	res = plan(viewerTok, "")
	if res.Wait != nil || s.Sess.Get(res.Plan.SessionID) == nil {
		t.Fatalf("free slot: wait = %+v, session opened = %v", res.Wait, s.Sess.Get(res.Plan.SessionID) != nil)
	}

	// A session's own slot never makes it wait (a seek replans it).
	sid := res.Plan.SessionID
	s.Sess.Slots.Acquire("mse:"+sid+":1", 1)
	if res = plan(viewerTok, sid); res.Wait != nil {
		t.Fatal("a session waited for its own slot")
	}

	// No limit: never waits.
	cfg := s.St.Config()
	cfg.MaxTranscodes = 0
	s.St.SaveConfig(cfg)
	s.Sess.Slots.Acquire("mse:bobs:2", 0)
	if res = plan(adminTok, ""); res.Wait != nil {
		t.Fatal("waited with no limit")
	}
}
