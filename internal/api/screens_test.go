package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
	"lex/internal/store"
	"lex/internal/stream"
)

const fcast4 = "fcast4" // screens.FCast with a key

// screenServer is castServer with a TV found on the network.
func screenServer(t *testing.T, kind string) (s *Server, h http.Handler, token string, itemID int64, tv *screenstest.TV) {
	t.Helper()
	s, h, token, itemID, _, _ = castServer(t)
	s.ListenAddr = ":8420"
	switch kind {
	case screens.FCast:
		tv = screenstest.NewFCast(t)
	case fcast4:
		tv, kind = screenstest.NewFCast4(t), screens.FCast
	default:
		tv = screenstest.NewCast(t)
	}
	s.screens.found = []screens.Device{{ID: "tv1", Name: "Den", Kind: kind, Addr: tv.Addr, Key: tv.Key}}
	s.screens.foundAt = time.Now()
	t.Cleanup(s.StopScreens)
	return
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func playingNow(t *testing.T, h http.Handler, token string) (screenPlayView, bool) {
	t.Helper()
	var res struct{ Playing []screenPlayView }
	json.Unmarshal(adminRequest(t, h, token, "GET", "/api/screens/playing", "").Body.Bytes(), &res)
	if len(res.Playing) == 0 {
		return screenPlayView{}, false
	}
	return res.Playing[0], true
}

func playBody(itemID int64, extra string) string {
	return `{"itemId":` + itoa(itemID) + `,"subtitle":-1` + extra + `}`
}

func TestPlayOnScreen(t *testing.T) {
	for _, kind := range []string{screens.Cast, screens.FCast, fcast4} {
		t.Run(kind, func(t *testing.T) {
			s, h, token, itemID, tv := screenServer(t, kind)
			if w := adminRequest(t, h, token, "GET", "/api/screens", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"Den"`) {
				t.Fatalf("screens: %d %s", w.Code, w.Body)
			}
			if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, `,"start":20`)); w.Code != 200 {
				t.Fatalf("play: %d %s", w.Code, w.Body)
			}
			eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })
			l := tv.Loads()[0]
			if l.Start != 20 || l.Title != "Movie.mp4" || !strings.HasPrefix(l.URL, "http://127.0.0.1:8420/api/files/") {
				t.Fatalf("load = %+v", l)
			}
			// The TV has no cookie: the address itself opens the file.
			w := adminRequest(t, h, "", "GET", strings.TrimPrefix(l.URL, "http://127.0.0.1:8420"), "")
			if w.Code != 200 || w.Body.Len() != 4096 {
				t.Errorf("the TV gets %d, %d bytes", w.Code, w.Body.Len())
			}
			ctl := func(body string) {
				t.Helper()
				if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/control", body); w.Code != 200 {
					t.Errorf("%s: %d %s", body, w.Code, w.Body)
				}
			}
			ctl(`{"action":"pause"}`)
			eventually(t, "the TV paused", func() bool { st, _, _ := tv.Now(); return st == "paused" })
			ctl(`{"action":"seek","value":55}`)
			ctl(`{"action":"resume"}`)
			eventually(t, "the TV playing on from 55", func() bool { st, pos, _ := tv.Now(); return st == "playing" && pos == 55 })
			ctl(`{"action":"stop"}`)
			if _, ok := playingNow(t, h, token); ok {
				t.Error("still playing after stop")
			}
			eventually(t, "the TV stopped", func() bool { st, _, _ := tv.Now(); return st == "" })
			u, _ := s.St.TokenUser(token)
			it, _ := s.St.ItemForUser(itemID, u.ID)
			if it.UserData == nil || it.UserData.Position < 55 || it.UserData.Position > 60 {
				t.Errorf("saved %+v", it.UserData)
			}
			if n := s.Sess.Active(); n != 0 {
				t.Errorf("%d sessions left open", n)
			}
		})
	}
}

// Another app is only replaced when asked to, and only allowed users play.
func TestScreenPermission(t *testing.T) {
	s, h, token, itemID, tv := screenServer(t, screens.Cast)
	tv.App = "YouTube"
	if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, "")); w.Code != 409 || !strings.Contains(w.Body.String(), "YouTube") {
		t.Fatalf("busy: %d %s", w.Code, w.Body)
	}
	if len(tv.Loads()) != 0 {
		t.Fatal("played over another app")
	}
	if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, `,"replace":true`)); w.Code != 200 {
		t.Fatalf("replace: %d %s", w.Code, w.Body)
	}
	eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })

	guest, err := s.St.CreateUser("guest", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	gt, _ := s.St.CreateToken(guest.ID, "Test", "127.0.0.1")
	if w := adminRequest(t, h, gt, "GET", "/api/screens", ""); w.Code != 403 {
		t.Errorf("guest lists TVs: %d", w.Code)
	}
	if _, err := s.St.UpdateConfig(func(c *store.Config) error { c.PlayOnTV = "everyone"; return nil }); err != nil {
		t.Fatal(err)
	}
	if w := adminRequest(t, h, gt, "GET", "/api/screens", ""); w.Code != 200 {
		t.Errorf("guest with everyone: %d", w.Code)
	}
	// Others don't see what plays, can't control it, and are told of it.
	if _, ok := playingNow(t, h, gt); ok {
		t.Error("guest sees the admin's play")
	}
	if w := adminRequest(t, h, gt, "POST", "/api/screens/tv1/control", `{"action":"stop"}`); w.Code != 404 {
		t.Errorf("guest controls it: %d", w.Code)
	}
	s.ListenAddr = "127.0.0.1:8420"
	if w := adminRequest(t, h, token, "GET", "/api/screens", ""); w.Code != 403 {
		t.Errorf("listening on this machine alone: %d", w.Code)
	}
}

// surroundEpisodes adds a show with n HEVC episodes with 5.1 AAC.
func surroundEpisodes(t *testing.T, s *Server, n int) []int64 {
	t.Helper()
	dir := t.TempDir()
	lib, _ := s.St.CreateLibrary("Shows", "shows", []string{dir})
	show, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "show", Title: "Show", Path: dir})
	season, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "season", ParentID: show, ShowID: show, Season: 1, Title: "Season 1", Path: dir + "/1"})
	info := &store.MediaInfo{Duration: 100, Bitrate: 4_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "hevc", Width: 1920, Height: 1080, BitDepth: 8, CodecString: "hvc1.1.6.L120.90", Default: true},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 6, CodecString: "mp4a.40.2", Default: true},
	}}
	var ids []int64
	for i := range n {
		path := filepath.Join(dir, itoa(int64(i))+".mp4")
		if err := writeFile(path, make([]byte, 4096)); err != nil {
			t.Fatal(err)
		}
		id, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "episode", ParentID: season, ShowID: show, Season: 1, Episode: i + 1, Title: "Secret", Path: path})
		f, err := s.St.InsertFile(&store.File{ItemID: id, LibraryID: lib.ID, Path: path, Size: 4096, Mtime: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.St.SaveProbe(f, info, ""); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// A TV that fails on surround sound and HEVC ends up with what it plays, and
// gets that from the start the next time.
func TestScreenFallback(t *testing.T) {
	s, h, token, _, tv := screenServer(t, screens.Cast)
	eps := surroundEpisodes(t, s, 1)
	tv.Refuse = func(l screenstest.Load) string {
		if strings.Contains(l.URL, "/direct") || strings.Contains(l.URL, "vc=1") {
			return "no HEVC here"
		}
		if strings.Contains(l.URL, "ch=6") {
			return "no surround"
		}
		return ""
	}
	play := func() {
		t.Helper()
		if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(eps[0], "")); w.Code != 200 {
			t.Fatalf("play: %d %s", w.Code, w.Body)
		}
		eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })
	}
	play()
	n := len(tv.Loads())
	if n < 2 {
		t.Fatalf("loads = %+v", tv.Loads())
	}
	if l := s.St.ScreenLimits("tv1"); l.Stereo+l.H264 != 0 {
		t.Errorf("remembered before it played: %+v", l)
	}
	tv.At(screenProof + 1)
	eventually(t, "limits remembered", func() bool { return s.St.ScreenLimits("tv1").Stereo > 0 })
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"stop"}`)
	play()
	if got := len(tv.Loads()) - n; got != 1 {
		t.Errorf("%d loads the second time: %+v", got, tv.Loads()[n:])
	}

	// Nothing it can play: the remote says so, and the TV is given back.
	tv.Refuse = func(screenstest.Load) string { return "broken" }
	adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(eps[0], ""))
	eventually(t, "the error", func() bool { v, _ := playingNow(t, h, token); return v.State == "failed" && v.Error != "" })
	if s.Sess.Active() != 0 {
		t.Error("a session is left open")
	}
}

func TestScreenNextEpisode(t *testing.T) {
	s, h, token, _, tv := screenServer(t, screens.FCast)
	eps := surroundEpisodes(t, s, 2)
	w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(eps[0], `,"autoplay":true,"hideSpoilers":true`))
	if w.Code != 200 {
		t.Fatalf("play: %d %s", w.Code, w.Body)
	}
	eventually(t, "playing", func() bool { st, _, _ := tv.Now(); return st == "playing" })
	if l := tv.Loads()[0]; l.Title != "Show · S01E01" {
		t.Errorf("title %q gives the episode away or is wrong", l.Title)
	}
	tv.At(99)
	tv.Finish()
	eventually(t, "the next episode", func() bool { v, _ := playingNow(t, h, token); return v.ItemID == eps[1] && v.State == "playing" })
	// After the last one the play is over.
	tv.At(99)
	tv.Finish()
	eventually(t, "the end", func() bool { _, ok := playingNow(t, h, token); return !ok })
}

// An admin stopping it in the dashboard stops the TV, and closing the player
// on the TV ends the play.
func TestScreenStoppedElsewhere(t *testing.T) {
	s, h, token, itemID, tv := screenServer(t, screens.Cast)
	play := func() {
		t.Helper()
		adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, ""))
		eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })
	}
	play()
	tv.Close()
	eventually(t, "closed", func() bool { _, ok := playingNow(t, h, token); return !ok })
	play()
	s.Sess.Kill(s.Sess.Snapshot()[0].ID)
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"pause"}`)
	eventually(t, "stopped", func() bool { st, _, _ := tv.Now(); return st == "" })
}

func TestScreenTryOrder(t *testing.T) {
	var got []screenTry
	for try, ok := (screenTry{}), true; ok; {
		got = append(got, try)
		plan := &stream.Plan{Method: "remux", VideoCopy: !try.h264 && !try.server, Surround: !try.stereo}
		if !plan.VideoCopy {
			plan.Method = "transcode"
		}
		try, ok = try.after(plan, "hevc")
	}
	want := []screenTry{{}, {stereo: true}, {stereo: true, h264: true}}
	if len(got) != len(want) {
		t.Fatalf("tries = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("try %d = %+v", i, got[i])
		}
	}
}

// Text subtitles go to an FCast v4 TV beside the original file; pictures
// have to become part of the video.
func TestScreenFCast4Subtitles(t *testing.T) {
	s, h, token, _, tv := screenServer(t, fcast4)
	ep := surroundEpisodes(t, s, 1)[0]
	files, _ := s.St.ItemFiles(ep)
	info := *files[0].Info
	info.Streams = append(info.Streams, store.Stream{Index: 2, Type: "subtitle", Codec: "subrip", Language: "eng", TextSub: true},
		store.Stream{Index: 3, Type: "subtitle", Codec: "hdmv_pgs_subtitle", Language: "eng"})
	if err := s.St.SaveProbe(files[0].ID, &info, ""); err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", `{"itemId":`+itoa(ep)+`,"subtitle":2}`)
	if w.Code != 200 {
		t.Fatalf("play: %d %s", w.Code, w.Body)
	}
	eventually(t, "the subtitles", func() bool { return len(tv.Subtitles()) == 1 })
	if l, sub := tv.Loads()[0], tv.Subtitles()[0]; !strings.Contains(l.URL, "/direct") || !strings.Contains(sub, "/subs/2.vtt?sid=") {
		t.Errorf("load %+v, subtitles %s", l, sub)
	}
	eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" && len(v.Tracks) == 2 })
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"subtitle","value":3}`)
	eventually(t, "a converted stream", func() bool { return len(tv.Loads()) == 2 && !strings.Contains(tv.Loads()[1].URL, "/direct") })
	eventually(t, "playing again", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"subtitle","value":-1}`)
	eventually(t, "the original again", func() bool { return len(tv.Loads()) == 3 && strings.Contains(tv.Loads()[2].URL, "/direct") })
}

func TestScreenNotAllowed(t *testing.T) {
	_, h, token, itemID, tv := screenServer(t, fcast4)
	tv.Ask = make(chan bool)
	adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, ""))
	eventually(t, "waiting", func() bool { v, _ := playingNow(t, h, token); return v.State == "waiting" })
	tv.Ask <- false
	eventually(t, "the refusal", func() bool {
		v, _ := playingNow(t, h, token)
		return v.State == "failed" && v.Error == "Den didn't allow it"
	})

	// Stopping it takes the question off the TV, without waiting for it.
	adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, ""))
	eventually(t, "waiting again", func() bool { v, _ := playingNow(t, h, token); return v.State == "waiting" })
	at := time.Now()
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"stop"}`)
	if d := time.Since(at); d > 2*time.Second {
		t.Errorf("stopping took %v", d)
	}
	eventually(t, "the question withdrawn", tv.Withdrawn)
}

// Also when it is stopped before anything says that the TV asks.
func TestScreenStoppedEarly(t *testing.T) {
	_, h, token, itemID, tv := screenServer(t, fcast4)
	tv.Ask = make(chan bool)
	adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, ""))
	time.Sleep(500 * time.Millisecond) // the TV asks by now
	if v, _ := playingNow(t, h, token); v.State != "starting" {
		t.Fatalf("it is %s", v.State)
	}
	at := time.Now()
	adminRequest(t, h, token, "POST", "/api/screens/tv1/control", `{"action":"stop"}`)
	if d := time.Since(at); d > 2*time.Second {
		t.Errorf("stopping took %v", d)
	}
	eventually(t, "the question withdrawn", tv.Withdrawn)
}
