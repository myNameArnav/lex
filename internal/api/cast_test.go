package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lex/internal/cache"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/trickplay"
)

// castServer is a server with one H.264/AAC MP4 movie (fileID) and a
// second file the same user can see (otherID).
func castServer(t *testing.T) (s *Server, h http.Handler, token string, itemID, fileID, otherID int64) {
	t.Helper()
	dir := t.TempDir()
	s, h = securityServer(t)
	s.DataDir = dir
	s.Sess = stream.NewManager(s.St, s.Log)
	s.Cache = cache.New(s.St, s.Log, t.TempDir())
	s.HLS = stream.NewHLS(filepath.Join(dir, "hls"), "ffmpeg", s.Log)
	s.Trick = trickplay.New(s.St, s.Log, "ffmpeg", filepath.Join(dir, "trickplay"))
	s.Subs = stream.NewSubs(filepath.Join(dir, "subs"), "ffmpeg", "ffprobe", s.Log)
	os.MkdirAll(filepath.Join(dir, "subs"), 0o700)
	admin, _ := s.St.CreateInitialAdmin("admin", "test-password-123")
	token, _ = s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	lib, _ := s.St.CreateLibrary("Movies", "movies", []string{dir})
	info := &store.MediaInfo{Duration: 100, Bitrate: 4_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1920, Height: 1080, BitDepth: 8, CodecString: "avc1.640028", Default: true},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2, CodecString: "mp4a.40.2", Default: true},
	}}
	add := func(name string) (int64, int64) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Repeat("x", 4096)), 0o600); err != nil {
			t.Fatal(err)
		}
		item, _ := s.St.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: name, Path: path})
		f, err := s.St.InsertFile(&store.File{ItemID: item, LibraryID: lib.ID, Path: path, Size: 4096, Mtime: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.St.SaveProbe(f, info, ""); err != nil {
			t.Fatal(err)
		}
		return item, f
	}
	itemID, fileID = add("Movie.mp4")
	_, otherID = add("Other.mp4")
	return
}

// castPlan asks for a plan for a Cast device as the player does, with the
// browser's own capabilities in the request (the server must replace them).
func castPlan(t *testing.T, h http.Handler, token string, itemID, fileID int64, cast map[string]string) (*httptest.ResponseRecorder, stream.Plan) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"itemId": itemID, "fileId": fileID, "audio": -1, "subtitle": -1, "sessionId": "cast1", "mode": "auto",
		"caps": map[string]any{"mse": true, "direct": map[string]bool{"mp4": true}, "video": map[string]bool{"h264": true}, "nativeVideo": map[string]bool{"h264": true}},
		"cast": cast})
	w := adminRequest(t, h, token, "POST", "/api/playback/plan", string(body))
	var res struct{ Plan stream.Plan }
	json.Unmarshal(w.Body.Bytes(), &res)
	return w, res.Plan
}

// A plan for a Cast device carries the session's stream key, names the
// device in the dashboard and says why it plays that way.
func TestCastPlan(t *testing.T) {
	s, h, token, itemID, fileID, _ := castServer(t)
	w, plan := castPlan(t, h, token, itemID, fileID, map[string]string{"profile": "chromecast", "device": "Living Room TV"})
	if w.Code != 200 {
		t.Fatalf("plan: %d %s", w.Code, w.Body)
	}
	if plan.Method != "direct" || !strings.Contains(plan.URL, "&k="+s.Sess.StreamKey("cast1")) {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Reasons) == 0 || plan.Reasons[0] != "cast to Chromecast" {
		t.Fatalf("reasons = %v", plan.Reasons)
	}
	sess := s.Sess.Get("cast1")
	if sess == nil || !sess.Cast || sess.Client != "Chromecast (Living Room TV)" || sess.Method != "direct" {
		t.Fatalf("session = %+v", sess)
	}
	// Back in the browser: the same session is the browser's again.
	if _, plan = castPlan(t, h, token, itemID, fileID, nil); len(plan.Reasons) > 0 && strings.HasPrefix(plan.Reasons[0], "cast") {
		t.Fatalf("browser plan still says cast: %v", plan.Reasons)
	}
	if sess := s.Sess.Get("cast1"); sess.Cast || strings.HasPrefix(sess.Client, "Chromecast") {
		t.Fatalf("session after casting stopped = %+v", sess)
	}
	if w, _ := castPlan(t, h, token, itemID, fileID, map[string]string{"profile": "nope"}); w.Code != 400 {
		t.Fatalf("unknown profile: %d", w.Code)
	}
}

// The receiver has no cookie: the stream key in the URL opens the
// session's own file (with CORS, for the receiver's page) and nothing else.
func TestCastStreamKeyScope(t *testing.T) {
	s, h, token, itemID, fileID, otherID := castServer(t)
	if w, _ := castPlan(t, h, token, itemID, fileID, map[string]string{"profile": "chromecast"}); w.Code != 200 {
		t.Fatalf("plan: %d %s", w.Code, w.Body)
	}
	key := s.Sess.StreamKey("cast1")
	get := func(method, path string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://lex.test"+path, nil)
		if cookie {
			r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	id, other := strconv.FormatInt(fileID, 10), strconv.FormatInt(otherID, 10)
	w := get("GET", "/api/files/"+id+"/direct?sid=cast1&k="+key, false)
	if w.Code != 200 || w.Body.Len() != 4096 || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("direct by key: %d, %d bytes, %q", w.Code, w.Body.Len(), w.Header())
	}
	for _, path := range []string{
		"/api/files/" + other + "/direct?sid=cast1&k=" + key,         // another file
		"/api/files/" + other + "/hls/index.m3u8?sid=cast1&k=" + key, // another file's HLS
		"/api/files/" + other + "/hls/master.m3u8?sid=cast1&k=" + key,
		"/api/files/" + other + "/subs/2.vtt?sid=cast1&k=" + key, // another file's subtitles
		"/api/files/" + id + "/direct?sid=cast1&k=wrong",
		"/api/files/" + id + "/direct?sid=other&k=" + key,
		"/api/files/" + id + "/trickplay?sid=cast1&k=" + key, // not a route the key opens
		"/api/items/" + strconv.FormatInt(itemID, 10) + "?sid=cast1&k=" + key,
	} {
		if w := get("GET", path, false); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", path, w.Code)
		}
	}
	// The key reaches the file's subtitles (here: no such track) and HLS.
	if w := get("GET", "/api/files/"+id+"/subs/9.vtt?sid=cast1&k="+key, false); w.Code == http.StatusUnauthorized {
		t.Errorf("subtitles by key: %d", w.Code)
	}
	if w := get("GET", "/api/files/"+id+"/hls/index.m3u8?sid=cast1&k="+key, false); w.Code != 200 || !strings.Contains(w.Body.String(), "k="+key) {
		t.Errorf("playlist by key: %d %s", w.Code, w.Body)
	}
	if w := get("GET", "/api/files/"+id+"/hls/master.m3u8?vc=1&ac=1&a=1&sid=cast1&k="+key, false); w.Code != 200 || !strings.Contains(w.Body.String(), `CODECS="avc1.640028,mp4a.40.2"`) || !strings.Contains(w.Body.String(), "index.m3u8?") {
		t.Errorf("master playlist by key: %d %s", w.Code, w.Body)
	}
	// A signed-in browser's own requests stay same-origin.
	if w := get("GET", "/api/files/"+id+"/direct?sid=cast1", true); w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("direct by cookie: %d %q", w.Code, w.Header())
	}
	if w := get("OPTIONS", "/api/files/"+id+"/hls/seg/0.ts", false); w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Headers") != "Range" {
		t.Errorf("preflight: %d %q", w.Code, w.Header())
	}
	// Stopping playback ends the key.
	s.Sess.Stop("cast1", 0)
	if w := get("GET", "/api/files/"+id+"/direct?sid=cast1&k="+key, false); w.Code != http.StatusUnauthorized {
		t.Errorf("key after stop: %d", w.Code)
	}
}
