package stream

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/store"
)

func TestSessionOwnership(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	original, err := m.Open(&Session{ID: "session", UserID: 1, ItemID: 10, FileID: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Session{{ID: "session", UserID: 2, ItemID: 10, FileID: 100}, {ID: "session", UserID: 1, ItemID: 20, FileID: 200}} {
		if _, err := m.Open(s); err == nil {
			t.Fatal("session takeover accepted")
		}
	}
	if m.Get("session").UserID != 1 {
		t.Fatal("session owner changed")
	}
	for _, pair := range [][2]int64{{2, 100}, {1, 200}} {
		if _, err := m.Find("session", pair[0], pair[1]); err == nil {
			t.Fatal("foreign session/file accepted")
		}
	}
	if got, err := m.Find("session", 1, 100); err != nil || got != original {
		t.Fatal("owner cannot retrieve session")
	}
	copy := m.Get("session")
	copy.UserID = 99
	if m.Get("session").UserID != 1 {
		t.Fatal("Get exposed mutable session")
	}
}

func TestConcurrentTranscodeLimitAndRemux(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	var wg sync.WaitGroup
	var started atomic.Int32
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		s, err := m.Open(&Session{ID: fmt.Sprintf("session-%d", i), UserID: 1, ItemID: int64(i)})
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			_, err := m.AttachJob(s, 1, true, func() (*Job, error) {
				started.Add(1)
				return &Job{done: make(chan struct{}), Params: Params{VideoCopy: false}}, nil
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, ErrLimit) {
			t.Fatal(err)
		}
	}
	if got := started.Load(); got != 1 {
		t.Fatalf("started %d transcodes; want 1", got)
	}
	s, _ := m.Open(&Session{ID: "remux", UserID: 1, ItemID: 99})
	if _, err := m.AttachJob(s, 1, false, func() (*Job, error) { return &Job{done: make(chan struct{}), Params: Params{VideoCopy: true}}, nil }); err != nil {
		t.Fatalf("remux blocked by transcode limit: %v", err)
	}
}

func TestKilledSessionStaysStopped(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	if _, err := m.Open(&Session{ID: "s", UserID: 1, ItemID: 10, FileID: 100}); err != nil {
		t.Fatal(err)
	}
	if !m.Kill("s") {
		t.Fatal("Kill of a live session reported false")
	}
	if m.Get("s") != nil {
		t.Fatal("killed session still listed")
	}
	// The player's next media request, heartbeat or replan must not revive it.
	if _, err := m.Find("s", 1, 100); !errors.Is(err, ErrStopped) {
		t.Fatalf("Find after Kill: %v, want ErrStopped", err)
	}
	if _, err := m.Heartbeat("s", 1, 50, false, ClientStats{}); !errors.Is(err, ErrStopped) {
		t.Fatalf("Heartbeat after Kill: %v, want ErrStopped", err)
	}
	if _, err := m.Open(&Session{ID: "s", UserID: 1, ItemID: 10, FileID: 100}); !errors.Is(err, ErrStopped) {
		t.Fatalf("Open after Kill: %v, want ErrStopped", err)
	}
	if m.Active() != 0 {
		t.Fatal("killed session re-created")
	}
	// A new play gets a new id and is unaffected.
	if _, err := m.Open(&Session{ID: "fresh", UserID: 1, ItemID: 10, FileID: 100}); err != nil {
		t.Fatalf("new session after Kill: %v", err)
	}
	// Unknown ids are not tombstoned.
	if m.Kill("nope") {
		t.Fatal("Kill of an unknown session reported true")
	}
	if _, err := m.Open(&Session{ID: "nope", UserID: 1, ItemID: 10, FileID: 100}); err != nil {
		t.Fatalf("unknown id blocked: %v", err)
	}
	// The tombstone expires.
	m.pruneKilled(time.Now().Add(killedTTL + time.Second))
	if _, err := m.Find("s", 1, 100); err != nil {
		t.Fatalf("tombstone not pruned: %v", err)
	}
}

// anon- ids are shared by every sid-less request for a file: a stop ends
// the current one without blocking that file for the user afterwards.
func TestKillDoesNotBlockAnonSessions(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	if _, err := m.Open(&Session{ID: "anon-100-1", UserID: 1, ItemID: 10, FileID: 100}); err != nil {
		t.Fatal(err)
	}
	if !m.Kill("anon-100-1") {
		t.Fatal("kill: no session")
	}
	if _, err := m.Open(&Session{ID: "anon-100-1", UserID: 1, ItemID: 10, FileID: 100}); err != nil {
		t.Fatalf("anon session blocked after a stop: %v", err)
	}
}

// Live TV joins programs mid-way: it saves no resume position and no
// watched mark, whatever the position. The id decides, not the field, so a
// session re-opened after a restart stays live.
func TestLiveSessionSavesNoProgress(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO libraries(id,name,kind,paths,created_at) VALUES(1,'Movies','movies','[]',0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,added_at,updated_at) VALUES(1,1,'movie','A','a',0,0),(2,1,'movie','B','b',0,0)`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(st, logx.New(10, false))
	for _, s := range []*Session{
		{ID: LivePrefix + "1", UserID: u.ID, ItemID: 1, FileID: 1, Duration: 3000},
		{ID: "vod", Live: true, UserID: u.ID, ItemID: 2, FileID: 2, Duration: 3000},
	} {
		if _, err := m.Open(s); err != nil {
			t.Fatal(err)
		}
		for _, pos := range []float64{600, 2990} {
			if _, err := m.Heartbeat(s.ID, u.ID, pos, false, ClientStats{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ud, _ := st.GetUserData(u.ID, 1); ud != (store.UserData{}) {
		t.Fatalf("live session saved %+v", ud)
	}
	// Jumping to the end without playing it saves the last real position.
	if ud, _ := st.GetUserData(u.ID, 2); ud.Played || ud.Position != 600 {
		t.Fatalf("on-demand session saved %+v, want position 600", ud)
	}
}

func TestSeekingToTheEndDoesNotFinishTitle(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO libraries(id,name,kind,paths,created_at) VALUES(1,'Movies','movies','[]',0)`,
		`INSERT INTO items(id,library_id,kind,title,sort_title,added_at,updated_at) VALUES(1,1,'movie','A','a',0,0),(2,1,'movie','B','b',0,0)`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(st, logx.New(10, false))
	// beat reports a position as if 10 s of wall time passed since the last one.
	beat := func(id string, pos float64) {
		t.Helper()
		m.mu.Lock()
		m.m[id].lastBeat = time.Now().Add(-10 * time.Second)
		m.mu.Unlock()
		if _, err := m.Heartbeat(id, u.ID, pos, false, ClientStats{}); err != nil {
			t.Fatal(err)
		}
	}
	data := func(item int64) store.UserData {
		ud, err := st.GetUserData(u.ID, item)
		if err != nil {
			t.Fatal(err)
		}
		return ud
	}

	if _, err := m.Open(&Session{ID: "a", UserID: u.ID, ItemID: 1, FileID: 1, Duration: 3000}); err != nil {
		t.Fatal(err)
	}
	beat("a", 100)
	beat("a", 2950) // scrubbed to the end: one heartbeat there isn't enough
	if ud := data(1); ud.Played || ud.Position != 100 {
		t.Fatalf("after scrubbing to the end: %+v", ud)
	}
	beat("a", 2960) // ...but playing the ending for a while is
	if ud := data(1); !ud.Played || ud.PlayCount != 1 {
		t.Fatalf("after playing the ending: %+v", ud)
	}
	beat("a", 1500) // went back: the mark is undone and progress resumes
	if ud := data(1); ud.Played || ud.PlayCount != 0 || ud.Position != 1500 {
		t.Fatalf("after seeking back: %+v", ud)
	}
	beat("a", 1510)
	if ud := data(1); ud.Played || ud.Position != 1510 {
		t.Fatalf("progress after seeking back: %+v", ud)
	}
	beat("a", 2990)
	if ud := data(1); !ud.Played || ud.PlayCount != 1 {
		t.Fatalf("after finishing: %+v", ud)
	}

	// A rewatch keeps the earlier watched mark when the viewer goes back.
	if err := st.MarkPlayed(u.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open(&Session{ID: "b", UserID: u.ID, ItemID: 2, FileID: 2, Duration: 3000}); err != nil {
		t.Fatal(err)
	}
	beat("b", 2900)
	beat("b", 2910)
	beat("b", 2920)
	if ud := data(2); !ud.Played || ud.PlayCount != 2 {
		t.Fatalf("rewatch finished: %+v", ud)
	}
	beat("b", 400)
	if ud := data(2); !ud.Played || ud.PlayCount != 1 || ud.Position != 400 {
		t.Fatalf("rewatch after seeking back: %+v", ud)
	}
}

// A session that keeps receiving bytes while its position stands still is
// logged once, and again when it moves; pauses and seeks don't count.
func TestWatchProgressFlagsDownloadsThatDontPlay(t *testing.T) {
	t0 := time.Now()
	s := &Session{lastPos: 6000, movedAt: t0}
	beat := func(after time.Duration, pos float64, paused bool, bytes int64) (string, string) {
		s.bytes = bytes
		stuck, resumed := s.watchProgress(t0.Add(after), pos, paused)
		s.lastPos, s.Paused = pos, paused
		return stuck, resumed
	}
	if stuck, _ := beat(30*time.Second, 6000, false, 500<<20); stuck != "" {
		t.Fatalf("logged before %s: %q", stuckAfter, stuck)
	}
	stuck, _ := beat(90*time.Second, 6000, false, 900<<20)
	if !strings.Contains(stuck, "no progress at 1:40:00 for 1m30s while 900 MB") {
		t.Fatalf("stuck message: %q", stuck)
	}
	if again, _ := beat(120*time.Second, 6000, false, 1000<<20); again != "" {
		t.Fatalf("logged the same stall twice: %q", again)
	}
	if _, resumed := beat(130*time.Second, 6005, false, 1000<<20); !strings.Contains(resumed, "at 1:40:05 after 2m10s") {
		t.Fatalf("resumed message: %q", resumed)
	}
	// Paused with a full buffer: nothing moves, nothing is wrong.
	beat(140*time.Second, 6005, true, 1000<<20)
	if stuck, _ := beat(300*time.Second, 6005, true, 2000<<20); stuck != "" {
		t.Fatalf("paused session logged: %q", stuck)
	}
	// Standing still with little delivered (slow network): not this warning.
	beat(310*time.Second, 6005, false, 2000<<20)
	if stuck, _ := beat(400*time.Second, 6005, false, 2010<<20); stuck != "" {
		t.Fatalf("slow session logged: %q", stuck)
	}
}

func TestEventAllowedRateLimits(t *testing.T) {
	m := &Manager{m: map[string]*Session{"s": {ID: "s", UserID: 1}}}
	if _, ok := m.EventAllowed("s", 2); ok {
		t.Fatal("another user's session accepted events")
	}
	if s, _ := m.EventAllowed("missing", 1); s != nil {
		t.Fatal("unknown session found")
	}
	n := 0
	for i := 0; i < 100; i++ {
		if _, ok := m.EventAllowed("s", 1); ok {
			n++
		}
	}
	if n != 20 {
		t.Fatalf("burst allowed %d events, want 20", n)
	}
	m.m["s"].eventAt = m.m["s"].eventAt.Add(-9 * time.Second)
	if _, ok := m.EventAllowed("s", 1); !ok {
		t.Fatal("budget didn't refill")
	}
}

func TestShutdownRecordsOpenSessions(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	u, err := st.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, logx.New(10, false))
	var ended []string
	m.OnEnd = func(id string) { ended = append(ended, id) }
	s, err := m.Open(&Session{ID: "playing", UserID: u.ID, UserName: "viewer", ItemID: 1, FileID: 1, Title: "A", Duration: 3000})
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	s.Watched = 600
	m.mu.Unlock()
	m.Shutdown()
	select {
	case <-s.Ended():
	default:
		t.Fatal("session's media responses were not told to end")
	}
	if len(ended) != 1 || ended[0] != "playing" {
		t.Fatalf("OnEnd ran for %q", ended)
	}
	h, err := st.History(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 || h[0].Title != "A" || h[0].Watched != 600 {
		t.Fatalf("history = %+v", h)
	}
	if m.Active() != 0 {
		t.Fatal("sessions left open")
	}
	if _, err := m.Open(&Session{ID: "late", UserID: u.ID, ItemID: 1, FileID: 1}); !errors.Is(err, ErrShuttingDown) {
		t.Fatalf("open after shutdown: %v", err)
	}
}

func TestNearEnd(t *testing.T) {
	for _, c := range []struct {
		name              string
		pos, dur, credits float64
		want              bool
	}{
		// 2h30 film, no credits known: 12 minutes before the end isn't the end.
		{"long film 12 min left", 9000 - 720, 9000, 0, false},
		{"long film 5 min left", 9000 - 300, 9000, 0, true},
		// 92% still applies when it's under five minutes.
		{"40 min episode at 93%", 2232, 2400, 0, true},
		{"40 min episode at 90%", 2160, 2400, 0, false},
		// Over 20 minutes, the last two minutes always count.
		{"21 min episode, 110 s left", 1150, 1260, 0, true},
		{"short clip at 95%", 95, 100, 0, true},
		// Known credits: reaching them is the end, earlier isn't.
		{"film at credits", 8400, 9000, 8400, true},
		{"film just before credits", 8300, 9000, 8400, false},
		// Long credits on a short episode: stopping when they roll finishes it.
		{"episode with long credits", 1200, 1500, 1200, true},
		// A "credits" mark in the first half is ignored (fallback rule).
		{"early credits ignored", 1000, 9000, 1000, false},
		{"no duration", 100, 0, 0, false},
		{"start", 0, 100, 0, false},
	} {
		if got := nearEnd(c.pos, c.dur, c.credits); got != c.want {
			t.Errorf("%s: nearEnd(%v, %v, %v) = %v, want %v", c.name, c.pos, c.dur, c.credits, got, c.want)
		}
	}
}

// The cache copy of one file waits for playback of another file from the
// hard drive: a direct stream waiting on the disk, or a remux or HLS stream
// (ffmpeg reads the file; it isn't timed) of a file that isn't cached.
func TestDiskBound(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	uncached := func(id int64) bool { return id != 3 } // file 3 is on the SSD
	running := &Job{done: make(chan struct{})}
	finished := &Job{done: make(chan struct{})}
	close(finished.done)
	now := time.Now().Unix()
	for _, c := range []struct {
		name string
		s    Session
		want bool
	}{
		{"direct, disk-bound", Session{FileID: 2, active: 1, DiskWait: 0.8}, true},
		{"direct, keeping up", Session{FileID: 2, active: 1, DiskWait: 0.1}, false},
		{"remux of an uncached file", Session{FileID: 2, job: running}, true},
		{"remux, paused", Session{FileID: 2, job: running, Paused: true}, false},
		{"remux finished", Session{FileID: 2, job: finished}, false},
		{"remux of a cached file", Session{FileID: 3, job: running}, false},
		{"remux of the file being copied", Session{FileID: 1, job: running}, false},
		{"HLS, fetching", Session{FileID: 2, HLS: true, LastSeen: now}, true},
		{"HLS, gone quiet", Session{FileID: 2, HLS: true, LastSeen: now - 120}, false},
		{"live TV", Session{FileID: 2, HLS: true, LastSeen: now, Live: true}, false},
	} {
		s := c.s
		m.m = map[string]*Session{"s": &s}
		if got := m.DiskBound(1, uncached); got != c.want {
			t.Errorf("%s: DiskBound = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDiskBoundLowBuffer(t *testing.T) {
	s := &Session{FileID: 2, active: 1, DiskWait: 0.3, beats: 1, lastBeat: time.Now(), Client_: ClientStats{BufferAhead: 2}}
	m := &Manager{m: map[string]*Session{"view": s}}
	uncached := func(id int64) bool { return id == 2 }
	if !m.DiskBound(1, uncached) {
		t.Fatal("copy competed with a short buffer")
	}
	if m.DiskBound(2, uncached) || m.DiskBound(1, func(int64) bool { return false }) {
		t.Fatal("held back the same file or an SSD reader")
	}
	for _, tc := range []struct {
		name string
		edit func(*Session)
	}{
		{"recovered", func(s *Session) { s.Client_.BufferAhead = 10 }},
		{"unknown", func(s *Session) { s.Client_.BufferAhead = 0 }},
		{"paused", func(s *Session) { s.Paused = true }},
		{"stale", func(s *Session) { s.lastBeat = time.Now().Add(-time.Minute) }},
		{"network", func(s *Session) { s.DiskWait = 0.05 }},
		{"idle", func(s *Session) { s.active = 0 }},
	} {
		copy := *s
		tc.edit(&copy)
		m.m["view"] = &copy
		if m.DiskBound(1, uncached) {
			t.Errorf("still blocked: %s", tc.name)
		}
	}
	m.m["view"] = s
	s.Client_ = ClientStats{Buffering: true}
	if !m.DiskBound(1, uncached) {
		t.Fatal("ignored explicit buffering")
	}
}

func TestPlayingPosition(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	if _, ok := m.Playing(1); ok {
		t.Fatal("playing with no sessions")
	}
	m.m["d"] = &Session{FileID: 1, Position: 50, active: 1}
	if pos, ok := m.Playing(1); !ok || pos != -1 {
		t.Fatalf("direct: %v %v, want -1 true", pos, ok)
	}
	m.m["r"] = &Session{FileID: 1, Position: 600, job: &Job{done: make(chan struct{})}}
	if pos, ok := m.Playing(1); !ok || pos != 600 {
		t.Fatalf("remux: %v %v, want 600 true", pos, ok)
	}
}

func TestHeartbeatJobProgress(t *testing.T) {
	s := &Session{ID: "live", UserID: 1, Live: true, job: &Job{prog: Progress{FPS: 24}}}
	m := &Manager{m: map[string]*Session{s.ID: s}}
	beat := func() *Session {
		t.Helper()
		got, err := m.Heartbeat(s.ID, s.UserID, 0, true, ClientStats{})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := beat()
	s.job = nil
	if first.Job == nil || first.Job.FPS != 24 {
		t.Fatalf("missing encoder snapshot: %+v", first.Job)
	}
	if beat().Job != nil {
		t.Fatal("stale progress after encoder detached")
	}
}

func TestStartupHeartbeatFirstValidWins(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	_, err := m.Open(&Session{ID: "start", UserID: 1, ItemID: 10, Method: "direct", Extra: true})
	if err != nil {
		t.Fatal(err)
	}
	bad := 9
	for i, x := range []*store.Startup{{Entry: "bad", Frame: 1}, {Entry: "play", Plan: 10, Bytes: &bad, Frame: 100}, {Entry: "play", Details: 5, Plan: 2, Frame: 30}, {Entry: "next", Frame: 600001}, {Entry: "resume", Frame: 420, Method: "untrusted"}, nil, {Entry: "play", Frame: 100}} {
		s, err := m.Heartbeat("start", 1, 0, true, ClientStats{Startup: x})
		if err != nil {
			t.Fatal(err)
		}
		got := s.Client_.Startup
		if i < 4 && got != nil || i >= 4 && (got == nil || got.Frame != 420 || got.Method != "direct") {
			t.Fatalf("heartbeat %d: %+v", i, got)
		}
	}
}
