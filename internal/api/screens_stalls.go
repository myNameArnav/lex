package api

import (
	"math"
	"time"

	"lex/internal/screens"
	"lex/internal/stream"
)

// screenRefill is how long after a change made here (a seek, another track)
// a TV that fills its buffer is taken to do so because of it.
const screenRefill = 3 * time.Second

// screenStalls counts how often a TV ran out of video in the middle of a
// title, as the browser's player does for itself.
type screenStalls struct {
	playing bool // it has played, so buffering isn't the start any more
	count   int
	secs    float64
	since   time.Time // zero unless it is stalled
}

// see takes a report from the TV. asked: the viewer caused it, by seeking or
// changing tracks.
func (x *screenStalls) see(st screens.State, asked bool, now time.Time) {
	if st == screens.Buffering {
		if x.playing && !asked && x.since.IsZero() {
			x.count++
			x.since = now
		}
		// Until it plays again this is the same wait.
		x.playing = false
		return
	}
	x.playing = st == screens.Playing
	if !x.since.IsZero() {
		x.secs += now.Sub(x.since).Seconds()
		x.since = time.Time{}
	}
}

func (x *screenStalls) stats(buffering bool, now time.Time) stream.ClientStats {
	cs := stream.ClientStats{Buffering: buffering, BufferEvents: x.count, BufferSeconds: x.secs}
	if !x.since.IsZero() {
		cs.BufferSeconds += now.Sub(x.since).Seconds()
	}
	return cs
}

// askedLocked reports whether st follows from something the viewer did: just
// now from here, or a jump made with the TV's own remote.
func (p *screenPlay) askedLocked(st screens.Status) bool {
	return time.Since(p.touched) < screenRefill || math.Abs(st.Position-p.positionLocked()) > screenRefill.Seconds()
}

// touch notes that the viewer, or automatic skipping, changes what plays.
func (p *screenPlay) touch() {
	p.mu.Lock()
	p.touched = time.Now()
	p.mu.Unlock()
}
