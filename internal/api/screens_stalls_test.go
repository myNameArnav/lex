package api

import (
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/stream"
)

func TestScreenStallCount(t *testing.T) {
	var x screenStalls
	at := time.Unix(1000, 0)
	see := func(st screens.State, asked bool, after time.Duration) {
		at = at.Add(after)
		x.see(st, asked, at)
	}
	check := func(what string, count int, secs float64) {
		t.Helper()
		if cs := x.stats(false, at); cs.BufferEvents != count || cs.BufferSeconds != secs {
			t.Fatalf("%s: %d stalls, %.0fs; want %d, %.0fs", what, cs.BufferEvents, cs.BufferSeconds, count, secs)
		}
	}
	see(screens.Buffering, false, 0)
	see(screens.Playing, false, 5*time.Second)
	check("the start", 0, 0)
	see(screens.Buffering, true, time.Second)
	see(screens.Buffering, false, 4*time.Second)
	see(screens.Playing, false, time.Second)
	check("a slow seek", 0, 0)
	see(screens.Buffering, false, time.Minute)
	see(screens.Buffering, false, 2*time.Second)
	check("during a stall", 1, 2)
	see(screens.Playing, false, time.Second)
	check("after it", 1, 3)
	see(screens.Paused, false, time.Minute)
	see(screens.Buffering, false, time.Minute)
	see(screens.Playing, false, time.Second)
	check("resuming", 1, 3)
}

// The dashboard shows a TV's stalls, and doesn't take what it can't tell for
// an empty buffer or a conversion.
func TestScreenSessionStats(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		r.play(r.eps[0], "")
		now := func() stream.Session {
			l := r.s.Sess.Snapshot()
			if len(l) != 1 {
				return stream.Session{}
			}
			return l[0]
		}
		s := now()
		if !s.Screen {
			r.Error("not marked as a TV")
		}
		if (s.Method == "direct") != (len(s.Reasons) == 0) {
			r.Errorf("%s because of %q", s.Method, s.Reasons)
		}
		if r.s.screens.found[0].Kind == screens.FCast && r.s.screens.found[0].Key == "" {
			return // FCast v3 has no word for buffering
		}
		r.tv.Buffer()
		eventually(r.T, "a stall", func() bool { cs := now().Client_; return cs.Buffering && cs.BufferEvents == 1 })
		r.tv.Resume()
		eventually(r.T, "playing on", func() bool { cs := now().Client_; return !cs.Buffering && cs.BufferEvents == 1 && cs.BufferSeconds > 0 })
		r.control(`{"action":"seek","value":500}`, 200)
		r.tv.Buffer()
		eventually(r.T, "the refill", func() bool { return now().Client_.Buffering })
		if n := now().Client_.BufferEvents; n != 1 {
			r.Errorf("a seek counted as a stall: %d", n)
		}
	})
}
