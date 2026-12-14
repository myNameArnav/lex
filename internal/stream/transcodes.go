package stream

import (
	"sort"
	"strings"
	"sync"
)

// Transcodes enforces the concurrent video-transcode limit across both
// delivery paths (MSE jobs and HLS jobs). Each running transcode holds one
// slot under a unique owner key until it stops.
type Transcodes struct {
	mu   sync.Mutex
	held map[string]bool
}

// Acquire takes a slot for owner, or reports false if limit (> 0) slots are
// already in use. Acquiring again for the same owner is a no-op.
func (t *Transcodes) Acquire(owner string, limit int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.held == nil {
		t.held = map[string]bool{}
	}
	if t.held[owner] {
		return true
	}
	if limit > 0 && len(t.held) >= limit {
		return false
	}
	t.held[owner] = true
	return true
}

// Release frees owner's slot (safe to call more than once).
func (t *Transcodes) Release(owner string) {
	t.mu.Lock()
	delete(t.held, owner)
	t.mu.Unlock()
}

// Count returns the number of running transcodes.
func (t *Transcodes) Count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.held)
}

// Owners lists the slots' owners, sorted.
func (t *Transcodes) Owners() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.held))
	for o := range t.held {
		out = append(out, o)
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
