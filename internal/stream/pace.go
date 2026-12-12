package stream

import (
	"time"
)

// Pacing for the MSE stream route (/stream), as HLS does for its encoder:
// the player buffers as much as the browser holds, and a browser that reads
// ahead of what it keeps (Firefox's network buffer, quota evictions) lets
// ffmpeg run minutes ahead, re-sending what gets thrown away. So ffmpeg is
// suspended once its output is paceAhead seconds past the player and
// continued when that drops under paceResume.
//
// The player's position comes from its heartbeats: one since the job
// started, at or after where it started (a heartbeat from before a seek says
// nothing about the new stream), extrapolated by the time since. Until such
// a heartbeat arrives the player is taken to be playing from the job's start
// (a browser can read a whole remux before its first heartbeat). Heartbeats
// that stop, or a player reporting it is buffering, continue the job (TCP
// backpressure still applies), so a player is never left without data. Stop
// always continues a suspended job before killing it.
const (
	paceAhead  = 120.0
	paceResume = 60.0
	// paceStale: heartbeats come every 5-30 s (player preference); older
	// than this, the position is unknown.
	paceStale = 75 * time.Second
)

// paceInput is what pacing knows about one stream.
type paceInput struct {
	now       time.Time
	jobStart  time.Time // when ffmpeg started
	from      float64   // where it started (seconds)
	outTime   float64   // how far it has written (seconds)
	beat      time.Time // last heartbeat
	pos       float64   // position in it
	paused    bool      // player paused at that heartbeat
	buffering bool      // player waiting for data at that heartbeat
	rate      float64   // playback rate (0 = 1)
	suspended bool
}

type paceAction int

const (
	paceKeep paceAction = iota
	paceSuspend
	paceContinue
)

// pace decides whether a stream's ffmpeg should be suspended or continued.
func pace(in paceInput) paceAction {
	ahead, known := paceAheadOf(in)
	switch {
	case !known:
		if in.suspended {
			return paceContinue
		}
	case in.suspended && ahead < paceResume:
		return paceContinue
	case !in.suspended && ahead > paceAhead:
		return paceSuspend
	}
	return paceKeep
}

// paceAheadOf is how far ffmpeg's output is past the player's estimated
// position now, and whether that position is known.
func paceAheadOf(in paceInput) (float64, bool) {
	beat, pos, paused := in.beat, in.pos, in.paused
	if beat.IsZero() || beat.Before(in.jobStart) || pos < in.from-2 {
		// No heartbeat for this stream yet: playing from its start.
		beat, pos, paused = in.jobStart, in.from, false
	} else if in.buffering {
		return 0, false
	}
	if in.now.Sub(beat) > paceStale {
		return 0, false
	}
	if !paused {
		rate := in.rate
		if rate <= 0 {
			rate = 1
		}
		pos += in.now.Sub(beat).Seconds() * rate
	}
	return in.outTime - pos, true
}

// paceJobsLocked applies pacing to every session's stream job (m.mu held).
func (m *Manager) paceJobsLocked(now time.Time) {
	for _, s := range m.m {
		m.paceLocked(s, now)
	}
}

// Pace applies pacing to the session's stream job now. The stream route
// calls it as it sends, so a fast reader is caught between ticks.
func (m *Manager) Pace(s *Session) {
	m.mu.Lock()
	m.paceLocked(s, time.Now())
	m.mu.Unlock()
}

func (m *Manager) paceLocked(s *Session, now time.Time) {
	j := s.job
	if j == nil {
		return
	}
	pr := j.Progress()
	if pr.Exited {
		return
	}
	beat := time.Time{}
	if s.beats > 0 {
		beat = s.lastBeat
	}
	switch pace(paceInput{
		now: now, jobStart: j.Started, from: j.Params.Start, outTime: pr.OutTime,
		beat: beat, pos: s.Position, paused: s.Paused, buffering: s.Client_.Buffering, rate: s.Client_.Rate,
		suspended: pr.Suspended,
	}) {
	case paceSuspend:
		j.Suspend()
	case paceContinue:
		j.Resume()
	}
}
