package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"lex/internal/logx"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/sysstats"
)

func heartbeatFixture(t testing.TB) (*Server, *store.User) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.DB().SetMaxOpenConns(1) // total_changes() is connection-local.
	u, err := st.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := st.CreateLibrary("Movies", "movies", []string{"/m"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Test", Path: "/m/Test.mkv"})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{St: st, Sess: stream.NewManager(st, logx.New(10, false)), Stats: &sysstats.Sampler{}}
	t.Cleanup(s.Sess.Shutdown)
	if _, err := s.Sess.Open(&stream.Session{ID: "test", UserID: u.ID, ItemID: id, Duration: 6000}); err != nil {
		t.Fatal(err)
	}
	return s, u
}

func heartbeatChanges(t testing.TB, s *Server) int {
	t.Helper()
	var n int
	if err := s.St.DB().QueryRow("SELECT total_changes()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func BenchmarkPlaybackHeartbeat(b *testing.B) {
	for _, paused := range []bool{true, false} {
		b.Run(fmt.Sprintf("paused=%t", paused), func(b *testing.B) {
			s, u := heartbeatFixture(b)
			ctx := context.WithValue(context.Background(), userKey, u)
			beat := func(pos int) {
				body := fmt.Sprintf(`{"sessionId":"test","paused":%t,"position":%d,"stats":{"bufferAhead":60}}`, paused, pos)
				r := httptest.NewRequestWithContext(ctx, "POST", "/api/playback/progress", strings.NewReader(body))
				rec := httptest.NewRecorder()
				s.progress(rec, r)
				if rec.Code != 200 {
					b.Fatal(rec.Body.String())
				}
			}
			beat(120)
			start := heartbeatChanges(b, s)
			pos := 120
			for b.Loop() {
				if !paused {
					pos = 120 + (pos-119)%5000
				}
				beat(pos)
			}
			b.ReportMetric(float64(heartbeatChanges(b, s)-start)/float64(b.N), "rows/op")
		})
	}
}

func TestHeartbeatSkipsOnlySavedPositions(t *testing.T) {
	s, u := heartbeatFixture(t)
	beat := func(pos float64, paused bool, want int) {
		t.Helper()
		before := heartbeatChanges(t, s)
		sess, err := s.Sess.Heartbeat("test", u.ID, pos, paused, stream.ClientStats{})
		if err != nil {
			t.Fatal(err)
		}
		if sess.Position != pos || sess.Paused != paused {
			t.Fatal("stale session state")
		}
		if got := heartbeatChanges(t, s) - before; got != want {
			t.Fatalf("position %v paused %v: changed %d rows, want %d", pos, paused, got, want)
		}
	}
	beat(120, false, 1)
	beat(120, true, 0)
	beat(120, true, 0)
	beat(180, true, 1)
	beat(180, false, 0)
	beat(190, false, 1)
	beat(120, false, 1)
	if _, err := s.St.DB().Exec("CREATE TRIGGER fail_save BEFORE UPDATE ON user_data BEGIN SELECT RAISE(ABORT, 'busy'); END"); err != nil {
		t.Fatal(err)
	}
	beat(200, true, 0)
	if _, err := s.St.DB().Exec("DROP TRIGGER fail_save"); err != nil {
		t.Fatal(err)
	}
	beat(200, true, 1)
	beat(200, true, 0)
}
