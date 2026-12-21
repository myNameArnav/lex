package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/trickplay"
)

// Reuse one session to keep a long benchmark from accumulating sessions.
// The file is already probed. Planning should never need to decode it.
func episodePlan(t testing.TB) (*Server, func() *httptest.ResponseRecorder) {
	t.Helper()
	s, h := cacheServer(t)
	token := tvLibrary(t, s)
	dir := t.TempDir()
	s.Sess = stream.NewManager(s.St, s.Log)
	t.Cleanup(s.Sess.Shutdown)
	s.HLS = stream.NewHLS(filepath.Join(dir, "hls"), "ffmpeg", s.Log)
	s.Trick = trickplay.New(s.St, s.Log, "ffmpeg", filepath.Join(dir, "trick"))
	s.Subs = stream.NewSubs(filepath.Join(dir, "subs"), "ffmpeg", "ffprobe", s.Log)
	path := filepath.Join(dir, "episode.mp4")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	db := s.St.DB()
	if _, err := db.Exec("UPDATE files SET path=? WHERE item_id=6", path); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO segments(item_id,kind,start,end) VALUES(6,'credits',1260,1300)"); err != nil {
		t.Fatal(err)
	}
	files, err := s.St.ItemFiles(6)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v: %v", files, err)
	}
	id := files[0].ID
	if err := s.St.SaveProbe(id, &store.MediaInfo{Format: "mp4", Duration: 1300, Streams: []store.Stream{{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720}, {Index: 1, Type: "audio", Codec: "aac", Channels: 2}}}, ""); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"itemId":6,"fileId":%d,"sessionId":"probe","audio":-1,"subtitle":-1,"caps":{"mse":true,"direct":{"mp4":true},"video":{"h264":true},"nativeVideo":{"h264":true},"audio":{"aac":true}}}`, id)
	return s, func() *httptest.ResponseRecorder {
		return adminRequest(t, h, token, "POST", "/api/playback/plan", body)
	}
}

func TestEpisodePlanTitleAndCredits(t *testing.T) {
	s, plan := episodePlan(t)
	w := plan()
	var result struct {
		Title, Subtitle string
		Segments        []struct{ Start float64 }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || result.Title != "Show" || result.Subtitle != "S01E01 · One" || len(result.Segments) != 1 || result.Segments[0].Start != 1260 {
		t.Fatalf("unexpected plan: %s", w.Body)
	}
	if sess := s.Sess.Get("probe"); sess == nil || sess.CreditsAt != 1260 {
		t.Fatal("missing session credits")
	}
}

func BenchmarkEpisodePlan(b *testing.B) {
	_, plan := episodePlan(b)
	for b.Loop() {
		if w := plan(); w.Code != 200 {
			b.Fatal(w.Body.String())
		}
	}
}
