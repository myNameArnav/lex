package stream

import "time"

// An outside player (mpv, VLC, ... opening a play link) reports nothing back,
// so its position is estimated from how it reads the file. Two upper bounds,
// and the estimate is the lower of them:
//
//   - bytes: the player can't be past the data it has been sent. It reads
//     ahead, so this alone runs ahead by its buffer.
//   - clock: it can't be further than where it last seeked to plus the time
//     it has been playing since. A playing player keeps reading (to keep its
//     buffer full); a paused or closed one stops. So only time while data is
//     flowing counts, up to the last write. Once it has the
//     rest of the file there is nothing left to read, so from then on the
//     clock runs on its own (see atEOF).
//
// A read counts as playback (a "run") only once it has delivered a few
// seconds' worth: players open a file by reading its header and index (the
// MKV Cues or an MP4 moov near the end), and those short reads must not look
// like jumping to the end. A later read that starts where the run's data
// ends is the same run (a reconnect or the next chunk); one that starts
// anywhere else and delivers enough is a seek.
type readEstimate struct {
	size int64
	dur  float64

	run       bool
	gen       int       // numbers the runs (readTracker.run)
	runEnd    int64     // furthest byte the current run has sent
	anchorPos float64   // position the run started at
	anchorAt  time.Time // when the run's request arrived
	// flow is the playing time counted since the run started, up to
	// lastWrite; a gap in the writes counts for at most flowGrace.
	flow      float64
	lastWrite time.Time
}

// flowGrace is the longest gap between writes that counts as playing time;
// a longer one was a pause and counts for nothing. Playing, a player reads every second or so; paused, its buffer
// fills and the writes stop.
const flowGrace = 10.0

// readTracker is one HTTP request's part in the estimate.
type readTracker struct {
	off, sent int64
	at        time.Time
	run       int // the run this read belongs to (readEstimate.gen), or 0
}

func newReadEstimate(size int64, dur float64) *readEstimate {
	if size <= 0 || dur <= 0 {
		return nil
	}
	return &readEstimate{size: size, dur: dur}
}

// atEOF reports whether the current run has sent the end of the file.
func (e *readEstimate) atEOF() bool { return e.run && e.runEnd >= e.size }

// posOf maps a byte offset to a time, assuming a steady bitrate.
func (e *readEstimate) posOf(off int64) float64 {
	return min(float64(off)/float64(e.size)*e.dur, e.dur)
}

// minRun is how much a read must deliver to count as playback: about three
// seconds of the file, within 256 KB to 4 MB.
func (e *readEstimate) minRun() int64 {
	b := int64(float64(e.size) / e.dur * 3)
	return min(max(b, 256<<10), 4<<20)
}

// gap is the playing time the time since the last write counts for: all of
// it while the reads keep coming, none after a pause.
func (e *readEstimate) gap(now time.Time) float64 {
	if g := max(now.Sub(e.lastWrite).Seconds(), 0); g <= flowGrace {
		return g
	}
	return 0
}

// wrote records n more bytes sent by r at now.
func (e *readEstimate) wrote(r *readTracker, n int64, now time.Time) {
	r.sent += n
	end := r.off + r.sent
	slack := e.minRun()
	switch {
	case e.run && r.run == e.gen:
	// A newer read that picks up where the run's data ends continues it.
	case e.run && !r.at.Before(e.anchorAt) && r.off >= e.runEnd-slack && r.off <= e.runEnd+slack:
		r.run = e.gen
	// Anything else becomes the run (a seek) once it has delivered enough.
	// Only a read newer than the current run can: a request still draining
	// from before a seek mustn't move the anchor back.
	case r.sent >= slack && (!e.run || !r.at.Before(e.anchorAt)):
		e.gen++
		r.run = e.gen
		e.run, e.runEnd, e.anchorPos, e.anchorAt = true, end, e.posOf(r.off), r.at
		// Timed from when it was asked for: it has been playing since.
		e.flow, e.lastWrite = min(now.Sub(r.at).Seconds(), flowGrace), now
		return
	default:
		return
	}
	e.flow += e.gap(now)
	e.lastWrite = now
	e.runEnd = max(e.runEnd, end)
}

// position is the estimated playback position at now, or -1 before any
// playback. It stays at the last read: a player that stops reading has
// paused or quit, and resuming a little early beats resuming past the point
// left off. Only once the player has the rest of the file (atEOF), when
// there is nothing left to read, does the clock run on its own.
func (e *readEstimate) position(now time.Time) float64 {
	if !e.run {
		return -1
	}
	gap := 0.0
	if e.atEOF() {
		// Stopping within the player's buffer of the end can read as
		// finishing.
		gap = max(now.Sub(e.lastWrite).Seconds(), 0)
	}
	return min(e.anchorPos+e.flow+gap, e.posOf(e.runEnd))
}
