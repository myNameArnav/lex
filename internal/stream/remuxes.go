package stream

import (
	"errors"
	"sync"
)

// A remux is cheap, but each is an ffmpeg process with its own memory and
// disk reads, so one account can't start any number of them.
const (
	remuxesPerUser = 6
	remuxesTotal   = 12
)

// ErrRemuxLimit is why a remux didn't start: too many are running.
var ErrRemuxLimit = errors.New("too many videos are streaming at once; stop one and try again")

// Remuxes caps the running remuxes across both delivery paths (MSE jobs and
// HLS runs), per user and in all. Each holds a slot under a unique owner key
// until its ffmpeg exits. Transcodes have their own limit (Transcodes).
type Remuxes struct {
	mu   sync.Mutex
	held map[string]int64 // owner: its user
}

// Acquire takes a slot for one of uid's remuxes, or reports false when the
// user or the server has too many.
func (r *Remuxes) Acquire(owner string, uid int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	mine := 0
	for _, u := range r.held {
		if u == uid {
			mine++
		}
	}
	if mine >= remuxesPerUser || len(r.held) >= remuxesTotal {
		return false
	}
	if r.held == nil {
		r.held = map[string]int64{}
	}
	r.held[owner] = uid
	return true
}

// Release frees owner's slot (safe to call more than once).
func (r *Remuxes) Release(owner string) {
	r.mu.Lock()
	delete(r.held, owner)
	r.mu.Unlock()
}
