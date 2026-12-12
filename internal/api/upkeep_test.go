package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/meta"
	"lex/internal/store"
	"lex/internal/stream"
)

func upkeepAdmin(t *testing.T) (*Server, func(method, path, body string) (int, string)) {
	t.Helper()
	s, h := securityServer(t)
	s.DataDir = t.TempDir()
	s.Images = meta.NewImageCache(filepath.Join(s.DataDir, "images"))
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	token, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	return s, func(method, path, body string) (int, string) {
		w := adminRequest(t, h, token, method, path, body)
		return w.Code, w.Body.String()
	}
}

// The settings page gets the settings without Live TV's lists, and saving
// it leaves them alone.
func TestConfigLeavesOutLiveTVLists(t *testing.T) {
	s, do := upkeepAdmin(t)
	c := s.St.Config()
	c.TVStreams = []store.TVStream{{ID: "1", Name: "News", URL: "https://example.com/news.m3u8"}}
	c.TVOrder, c.TVHidden = []string{"stream-1"}, []string{"stream-1"}
	if _, err := s.St.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	code, body := do("GET", "/api/admin/config", "")
	if code != 200 || strings.Contains(body, "news.m3u8") || strings.Contains(body, "stream-1") {
		t.Fatalf("GET config: %d %s", code, body)
	}
	if code, body = do("PUT", "/api/admin/config", body); code != 200 || strings.Contains(body, "news.m3u8") {
		t.Fatalf("PUT config: %d %s", code, body)
	}
	if got := s.St.Config(); len(got.TVStreams) != 1 || len(got.TVOrder) != 1 || len(got.TVHidden) != 1 {
		t.Fatalf("saving the page dropped Live TV: %+v %v %v", got.TVStreams, got.TVOrder, got.TVHidden)
	}
}

// Folder sizes are measured once and reused; clearing a cache measures again.
func TestAdminInfoCachesSizes(t *testing.T) {
	s, do := upkeepAdmin(t)
	size := func() int64 {
		code, body := do("GET", "/api/admin/info", "")
		var info struct{ ImageCache int64 }
		if code != 200 || json.Unmarshal([]byte(body), &info) != nil {
			t.Fatalf("info: %d %s", code, body)
		}
		return info.ImageCache
	}
	if n := size(); n != 0 {
		t.Fatalf("empty cache: %d", n)
	}
	os.WriteFile(filepath.Join(s.Images.Dir, "a.jpg"), make([]byte, 5000), 0o644)
	if n := size(); n != 0 {
		t.Fatalf("measured again within a minute: %d", n)
	}
	s.sizesMu.Lock()
	s.sizes.at = time.Now().Add(-2 * sizesMaxAge)
	s.sizesMu.Unlock()
	size() // stale: answers with the old sizes, refreshes in the background
	deadline := time.Now().Add(2 * time.Second)
	for size() != 5000 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := size(); n != 5000 {
		t.Fatalf("after the refresh: %d", n)
	}
	if code, _ := do("POST", "/api/admin/cache/clear", `{"kind":"images"}`); code != 200 {
		t.Fatal("clear failed")
	}
	if n := size(); n != 0 {
		t.Fatalf("after clearing: %d, want 0", n)
	}
}

func TestLogsSince(t *testing.T) {
	s, do := upkeepAdmin(t)
	s.Log = logx.New(5, false)
	for i := range 3 {
		s.Log.Infof("line %d", i)
	}
	get := func(q string) []logx.Line {
		code, body := do("GET", "/api/admin/logs"+q, "")
		var lines []logx.Line
		if code != 200 || json.Unmarshal([]byte(body), &lines) != nil {
			t.Fatalf("logs%s: %d %s", q, code, body)
		}
		return lines
	}
	all := get("")
	if len(all) != 3 || all[0].Seq != 1 || all[2].Seq != 3 {
		t.Fatalf("all: %+v", all)
	}
	if got := get("?since=2"); len(got) != 1 || got[0].Msg != "line 2" {
		t.Fatalf("since=2: %+v", got)
	}
	if got := get("?since=3"); len(got) != 0 {
		t.Fatalf("since=3: %+v", got)
	}
	// Ahead of the newest line (the server restarted): everything.
	if got := get("?since=99"); len(got) != 3 {
		t.Fatalf("since=99: %+v", got)
	}
	for i := range 6 {
		s.Log.Infof("more %d", i)
	}
	// Lines 4..9 logged, 5 kept (5..9): since=3 gets what's left.
	if got := get("?since=3"); len(got) != 5 || got[0].Seq != 5 {
		t.Fatalf("after wrap: %+v", got)
	}
	if code, _ := do("GET", "/api/admin/logs?since=x", ""); code != 400 {
		t.Fatalf("bad since: %d", code)
	}
}

// Resized artwork unused for a month goes; what's served stays.
func TestSweepResized(t *testing.T) {
	s, _ := upkeepAdmin(t)
	dir := filepath.Join(s.Images.Dir, "r")
	os.MkdirAll(dir, 0o755)
	old, used := filepath.Join(dir, "320-old.jpg"), filepath.Join(dir, "320-used.jpg")
	long := time.Now().Add(-40 * 24 * time.Hour)
	for _, p := range []string{old, used} {
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, long, long)
	}
	st, _ := os.Stat(used)
	touchResized(used, st.ModTime()) // served today
	if n := s.sweepResized(); n != 1 {
		t.Fatalf("removed %d, want 1", n)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("unused copy kept")
	}
	if _, err := os.Stat(used); err != nil {
		t.Error("used copy removed")
	}
}

func TestStreamSlow(t *testing.T) {
	ok := stream.ClientStats{BufferAhead: 30}
	for i, c := range []struct {
		cs     stream.ClientStats
		paused bool
		disk   float64
		job    *stream.Progress
		want   bool
	}{
		{ok, false, 0, nil, false},
		{stream.ClientStats{BufferAhead: 30, Buffering: true}, false, 0, nil, true},
		{stream.ClientStats{BufferAhead: 2}, false, 0, nil, true},
		{stream.ClientStats{BufferAhead: 2}, true, 0, nil, false},
		{ok, false, 0.4, nil, true},
		{ok, false, 0, &stream.Progress{Speed: 0.7}, true},
		{ok, false, 0, &stream.Progress{Speed: 0.7, Throttled: true}, false},
		{ok, false, 0, &stream.Progress{Speed: 1.4}, false},
	} {
		if got := streamSlow(c.cs, c.paused, c.disk, c.job); got != c.want {
			t.Errorf("case %d: %v, want %v", i, got, c.want)
		}
	}
}
