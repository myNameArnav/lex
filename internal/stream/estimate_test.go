package stream

import (
	"math"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/store"
)

// A two-hour film in 2 GB: about 278 KB a second.
const (
	estSize = int64(2_000_000_000)
	estDur  = 7200.0
)

func byteAt(pos float64) int64 { return int64(pos / estDur * float64(estSize)) }

// player replays an outside player's requests against an estimate. Times
// are seconds from t0.
type player struct {
	t  *testing.T
	e  *readEstimate
	t0 time.Time
}

func (p *player) time(sec float64) time.Time {
	return p.t0.Add(time.Duration(sec * float64(time.Second)))
}

// read is a request arriving at second at for off, delivering n bytes at
// once (a read-ahead burst, or a short header/index read).
func (p *player) read(at float64, off, n int64) *readTracker {
	r := &readTracker{off: off, at: p.time(at)}
	p.burst(r, at, n)
	return r
}

// burst delivers n bytes on r at second at, in 64 KB writes.
func (p *player) burst(r *readTracker, at float64, n int64) {
	for n > 0 {
		w := min(n, 64<<10)
		p.e.wrote(r, w, p.time(at))
		n -= w
	}
}

// play keeps r's buffer topped up from second from to to: what a playing
// player reads, a second's worth each second.
func (p *player) play(r *readTracker, from, to float64) {
	perSec := estSize / int64(estDur)
	for t := from + 1; t <= to; t++ {
		p.burst(r, t, perSec)
	}
}

func (p *player) at(sec, want, tol float64) {
	p.t.Helper()
	if got := p.e.position(); math.Abs(got-want) > tol {
		p.t.Errorf("at %.0fs: position %.1f, want %.1f (±%.0f)", sec, got, want, tol)
	}
}

func newPlayer(t *testing.T) *player {
	return &player{t: t, e: newReadEstimate(estSize, estDur), t0: time.Unix(1_000_000, 0)}
}

func TestEstimateOpeningReadsAreNotPlayback(t *testing.T) {
	p := newPlayer(t)
	p.read(0, 0, 200<<10)                 // header
	p.read(0.2, estSize-300<<10, 300<<10) // the index at the end
	p.at(5, -1, 0)
	// Then it plays from the start: 150 MB (~9 minutes) read ahead at once,
	// then reading as it plays.
	r := p.read(0.5, 0, 150<<20)
	p.play(r, 0.5, 60)
	p.at(60, 59.5, 0.5) // the clock bounds it, not the read-ahead
	p.play(r, 60, 300)
	p.at(300, 299.5, 0.5)
}

func TestEstimatePausedOrClosed(t *testing.T) {
	p := newPlayer(t)
	r := p.read(0, 0, 100<<20)
	p.play(r, 0, 120)
	// Paused (or closed) at 2:00: the reads stop, and so does the clock,
	// though the player holds minutes more than that. Never past the pause.
	p.at(121, 120, 0.5)
	p.at(3600, 120, 0.5)
	// Resumed after ten minutes: an hour later by the clock, a minute on.
	p.play(r, 720, 780)
	p.at(780, 180, 1)
}

func TestEstimateSeekAndReconnect(t *testing.T) {
	p := newPlayer(t)
	old := p.read(0, 0, 100<<20)
	p.play(old, 0, 30)
	p.at(30, 30, 0.5)
	// A seek to the middle: a new request there.
	seek := p.read(40, byteAt(3600), 50<<20)
	p.play(seek, 40, 70)
	p.at(70, 3630, 0.5)
	// The old request draining its last bytes doesn't drag it back.
	p.burst(old, 70, 8<<20)
	p.at(70, 3630, 0.5)
	// The connection drops and the player reconnects where it left off:
	// still the same run.
	again := p.read(71, seek.off+seek.sent, 4<<20)
	p.play(again, 71, 130)
	p.at(130, 3690, 0.5)
}

func TestEstimateSeekBack(t *testing.T) {
	p := newPlayer(t)
	r := p.read(0, byteAt(3000), 200<<20)
	p.play(r, 0, 60)
	p.at(60, 3060, 0.5)
	// Back ten minutes, to data sent before but no longer in the player's
	// cache: it asks for it again.
	back := p.read(70, byteAt(2470), 20<<20)
	p.play(back, 70, 80)
	p.at(80, 2480, 0.5)
}

// A small file can fit entirely in the player's cache on the first read.
func TestEstimateWholeFileThenSilence(t *testing.T) {
	p := newPlayer(t)
	p.e = newReadEstimate(17<<20, 900)
	p.read(0, 0, p.e.size)
	s := &Session{est: p.e, lastBeat: p.time(0)}
	for _, sec := range []float64{10, 45, 900} {
		if pos, ok := s.estimateTick(p.time(sec), false); !ok || pos != 0 || s.Watched != 0 {
			t.Fatalf("at %.0fs: saved %.1f, watched %.1f", sec, pos, s.Watched)
		}
	}
}

func TestEstimateSmallReadsElsewhereAreNotSeeks(t *testing.T) {
	p := newPlayer(t)
	r := p.read(0, 0, 100<<20)
	p.play(r, 0, 40)
	// A probe far away that delivers too little to be playback.
	p.read(30, byteAt(6000), 100<<10)
	p.at(40, 40, 0.5)
}

// The manager saves an outside player's estimate as it would a heartbeat:
// a resume point while playing, and a watched mark only after playing the
// ending, not just reading the index there.
func TestExternalPlayerProgress(t *testing.T) {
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
		`INSERT INTO items(id,library_id,kind,title,sort_title,added_at,updated_at) VALUES(1,1,'movie','A','a',0,0)`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	m := NewManager(st, logx.New(10, false))
	s, err := m.Open(&Session{ID: "ext", UserID: u.ID, ItemID: 1, FileID: 1, Duration: estDur})
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	m.ExternalRead(s, 0, estSize, estDur) // sets up s.est
	m.mu.Lock()
	m.m["ext"].lastBeat = t0
	m.mu.Unlock()
	p := &player{t: t, e: s.est, t0: t0}
	lock := func(f func()) { m.mu.Lock(); defer m.mu.Unlock(); f() }
	tick := func(sec float64) {
		t.Helper()
		var pos float64
		var ok bool
		lock(func() { pos, ok = s.estimateTick(t0.Add(time.Duration(sec*float64(time.Second))), true) })
		if ok {
			m.savePosition(s, pos)
		}
	}
	data := func() store.UserData {
		ud, err := st.GetUserData(u.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		return ud
	}

	lock(func() { p.read(0, estSize-300<<10, 300<<10) }) // the index at the end
	tick(5)
	if ud := data(); ud.Played || ud.Position != 0 {
		t.Fatalf("after the index read: %+v", ud)
	}
	lock(func() { r := p.read(1, 0, 150<<20); p.play(r, 1, 600) })
	tick(600)
	if ud := data(); ud.Played || math.Abs(ud.Position-(599-externalRewind)) > 1 {
		t.Fatalf("after ten minutes: %+v", ud)
	}
	// The player caches the remaining bytes and goes silent. Even after
	// the full runtime has elapsed, keep the last observed resume point.
	lock(func() { p.read(600, s.est.runEnd, estSize-s.est.runEnd) })
	tick(8000)
	if ud := data(); ud.Played || math.Abs(ud.Position-(599-externalRewind)) > 1 {
		t.Fatalf("after caching the rest and stopping: %+v", ud)
	}
	// Skips to the end credits and plays them out.
	lock(func() { r := p.read(8010, byteAt(7000), 20<<20); p.play(r, 8010, 8100) })
	tick(8020)
	tick(8100)
	if ud := data(); !ud.Played {
		t.Fatalf("after playing the ending: %+v", ud)
	}
}
