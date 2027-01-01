package stream

import (
	"sort"
	"strings"
	"sync"
)

// Transcodes enforces the concurrent video-transcode limit across both
// delivery paths (MSE jobs and HLS jobs). Each running transcode holds one
// slot under a unique owner key until it stops.
//
// Work that nobody is watching (AcquireBackground) uses a slot as well, but
// gives it up as soon as someone wants it to watch something: for viewers
// it counts as free.
type Transcodes struct {
	mu   sync.Mutex
	held map[string]func() // how to end background work; nil for a viewer's
}

// Acquire takes a slot for owner, or reports false if limit (> 0) slots are
// already in use. Acquiring again for the same owner is a no-op.
func (t *Transcodes) Acquire(owner string, limit int) bool {
	return t.acquire(owner, limit, nil)
}

// AcquireBackground is Acquire for work that makes way: end is called, and
// its slot given away, when a viewer needs the slot.
func (t *Transcodes) AcquireBackground(owner string, limit int, end func()) bool {
	return t.acquire(owner, limit, end)
}

func (t *Transcodes) acquire(owner string, limit int, end func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.held == nil {
		t.held = map[string]func(){}
	}
	if _, ok := t.held[owner]; ok {
		return true
	}
	if limit > 0 && len(t.held) >= limit {
		if end != nil || !t.makeWay() {
			return false
		}
	}
	t.held[owner] = end
	return true
}

// makeWay ends one background job (t.mu held), if there is one.
func (t *Transcodes) makeWay() bool {
	for o, end := range t.held {
		if end != nil {
			delete(t.held, o)
			end()
			return true
		}
	}
	return false
}

// Release frees owner's slot (safe to call more than once).
func (t *Transcodes) Release(owner string) {
	t.mu.Lock()
	delete(t.held, owner)
	t.mu.Unlock()
}

// Owners lists the owners of slots that viewers hold, sorted.
func (t *Transcodes) Owners() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.held))
	for o, end := range t.held {
		if end == nil {
			out = append(out, o)
		}
	}
	sort.Strings(out)
	return out
}

// Busy reports whether a new transcode for playback session sid would be
// refused now: a limit (> 0) is set and slots held for other sessions (or
// Live TV) fill it. sid's own slots don't count: a seek or a new plan
// replaces its job, freeing them first.
func (t *Transcodes) Busy(sid string, limit int) bool {
	if limit <= 0 {
		return false
	}
	n := 0
	for _, o := range t.Owners() {
		if sid == "" || SlotSession(o) != sid {
			n++
		}
	}
	return n >= limit
}

// SlotSession is the playback session a slot owner belongs to: MSE jobs own
// "mse:<session>:<n>" and HLS runs "hls:<session>:<n>". Live TV channels
// converted for every viewer at once own other keys: "" for those.
func SlotSession(owner string) string {
	rest, ok := strings.CutPrefix(owner, "mse:")
	if !ok {
		rest, ok = strings.CutPrefix(owner, "hls:")
	}
	if i := strings.LastIndexByte(rest, ':'); ok && i > 0 {
		return rest[:i]
	}
	return ""
}
