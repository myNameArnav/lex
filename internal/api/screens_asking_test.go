package api

import (
	"testing"
	"time"

	"lex/internal/screens"
)

// reachLimit plays until the TV has gone on by itself as often as it may, and
// then to the end of that title. Titles after the first: eps[0] and eps[1] in turn.
func (r *remoteTest) reachLimit() {
	r.Helper()
	queue := ""
	for i := range unattendedMax + 2 {
		if i > 0 {
			queue += ","
		}
		queue += itoa(r.eps[i%2])
	}
	r.play(r.eps[2], `,"autoplay":true,"queue":[`+queue+`]`)
	for i := range unattendedMax {
		r.tv.At(999)
		r.until("the end", func(v screenPlayView) bool { return v.Position >= 999 })
		r.tv.Finish()
		r.onEpisode(i % 2)
	}
	r.tv.At(999)
	r.tv.Finish()
}

func TestScreenStillWatching(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		r.tv.NoQueues = true
		r.reachLimit()
		v := r.until("the question", func(v screenPlayView) bool { return v.State == "asking" })
		if v.Next == "" {
			r.Errorf("nothing to go on to: %+v", v)
		}
		// The TV has its screen back, and nothing is left running for it.
		eventually(r.T, "the TV stopped", func() bool { st, _, _ := r.tv.Now(); return st == "" })
		if n := r.s.Sess.Active(); n != 0 {
			r.Errorf("%d sessions left open", n)
		}
		n := len(r.tv.Loads())
		r.control(`{"action":"pause"}`, 502)
		r.until("still the question", func(v screenPlayView) bool { return v.State == "asking" })
		r.control(`{"action":"next"}`, 200)
		r.onEpisode(unattendedMax % 2)
		if got := len(r.tv.Loads()) - n; got != 1 {
			r.Errorf("%d loads for the next", got)
		}
		// Someone was there: it goes on by itself again.
		r.tv.At(999)
		r.tv.Finish()
		r.onEpisode((unattendedMax + 1) % 2)
		r.control(`{"action":"stop"}`, 200)
	})
}

func TestScreenStillWatchingUnanswered(t *testing.T) {
	old := screenAsk
	t.Cleanup(func() { screenAsk = old })
	eachScreen(t, func(r *remoteTest) {
		r.tv.NoQueues = true
		screenAsk = 200 * time.Millisecond
		r.reachLimit()
		eventually(r.T, "the end", func() bool { _, on := playingNow(r.T, r.h, r.token); return !on })

		screenAsk = time.Minute
		r.reachLimit()
		r.until("the question", func(v screenPlayView) bool { return v.State == "asking" })
		at := time.Now()
		r.control(`{"action":"stop"}`, 200)
		if _, on := playingNow(r.T, r.h, r.token); on || time.Since(at) > 2*time.Second {
			r.Errorf("still there %v after stop", time.Since(at))
		}
	})
}

// What someone started on the TV meanwhile isn't replaced without asking.
func TestScreenStillWatchingElsewhere(t *testing.T) {
	r := newRemoteTest(t, screens.Cast)
	r.reachLimit()
	r.until("the question", func(v screenPlayView) bool { return v.State == "asking" })
	eventually(t, "the TV stopped", func() bool { st, _, _ := r.tv.Now(); return st == "" })
	r.tv.App = "YouTube"
	if w := adminRequest(t, r.h, r.token, "POST", "/api/screens/tv1/play", playBody(r.eps[0], "")); w.Code != 409 {
		t.Errorf("another title: %d %s", w.Code, w.Body)
	}
	n := len(r.tv.Loads())
	r.control(`{"action":"next"}`, 200)
	v := r.until("the reason", func(v screenPlayView) bool { return v.State == "failed" })
	if v.Error != "Den is showing YouTube now. Start the title again to replace it" || len(r.tv.Loads()) != n {
		t.Errorf("error %q, %d new loads", v.Error, len(r.tv.Loads())-n)
	}
}

// Plonk asks by itself, so there the titles go on for as long as it does.
func TestScreenStillWatchingPlonk(t *testing.T) {
	for _, c := range []struct {
		version string
		asks    bool
	}{{"0.1.4", true}, {"0.1.3", false}} {
		t.Run(c.version, func(t *testing.T) {
			r := queueTest(t)
			r.tv.Player, r.tv.Version = "Plonk", c.version
			queue := ""
			for i := range unattendedMax + 3 {
				queue += "," + itoa(r.eps[i%2])
			}
			r.play(r.eps[2], `,"autoplay":true,"queue":[`+queue[1:]+`]`)
			for i := range unattendedMax {
				r.tv.At(999)
				r.until("the end", func(v screenPlayView) bool { return v.Position >= 999 })
				r.tv.Advance()
				r.onEpisode(i % 2)
			}
			if l := r.last(); l.Autoplay != c.asks {
				t.Errorf("after %d titles the TV goes on by itself: %v", unattendedMax, l.Autoplay)
			}
		})
	}
}
