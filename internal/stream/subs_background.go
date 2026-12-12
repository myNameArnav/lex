package stream

import (
	"context"
	"errors"
	"time"

	"lex/internal/proc"
	"lex/internal/store"
)

// Background extraction. Extracting embedded subtitles reads the whole
// file; on the Pi's USB hard drive that read competed with playback (5.5
// GB in 2.6 min at 64% iowait). Prefetch and Index therefore go through
// one queue that extracts a file at a time, holding the background disk
// slot (proc.AcquireDisk), at the lowest CPU and I/O priority. While
// something is playing it only reads files from the SSD cache, like
// trickplay; a run reading the hard drive when playback starts is stopped
// and put back at the front of the queue. A track a viewer asks for
// (Serve) never waits for any of this: it takes over at once (extractNow).

// bgPoll is how often a waiting background extraction checks playback.
var bgPoll = 15 * time.Second

// Index extracts the embedded text subtitles of files one at a time in the
// background (for searching a whole show).
func (s *Subs) Index(files []*store.File) { s.enqueue(files, false) }

// Indexing reports whether f is waiting for (or in) background extraction.
func (s *Subs) Indexing(fileID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.indexQ[fileID]
	return ok
}

// enqueue adds files to the background queue, at the front if first.
func (s *Subs) enqueue(files []*store.File, first bool) {
	s.mu.Lock()
	if s.indexQ == nil {
		s.indexQ = map[int64]*store.File{}
	}
	var ids []int64
	for _, f := range files {
		if _, ok := s.indexQ[f.ID]; !ok || first {
			s.indexQ[f.ID] = f
			ids = append(ids, f.ID)
		}
	}
	if first {
		s.indexOrder = append(ids, s.indexOrder...)
	} else {
		s.indexOrder = append(s.indexOrder, ids...)
	}
	start := !s.indexing && len(s.indexQ) > 0
	s.indexing = s.indexing || start
	s.mu.Unlock()
	if start {
		go s.indexLoop()
	}
}

// canRun: while something is playing, only files read from the SSD cache.
func (s *Subs) canRun(f *store.File) bool {
	if s.Busy == nil || !s.Busy() {
		return true
	}
	return s.Resolve != nil && s.Resolve(f) != f.Path
}

func (s *Subs) indexLoop() {
	for {
		s.mu.Lock()
		var f *store.File
		for len(s.indexOrder) > 0 && f == nil {
			f = s.indexQ[s.indexOrder[0]]
			s.indexOrder = s.indexOrder[1:]
		}
		if f == nil {
			s.indexing = false
			s.indexQ = nil
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		err := s.background(f)
		s.mu.Lock()
		if errors.Is(err, proc.ErrYielded) {
			// Stopped for playback: first in line once it's over.
			s.indexOrder = append([]int64{f.ID}, s.indexOrder...)
			s.mu.Unlock()
			continue
		}
		delete(s.indexQ, f.ID)
		s.mu.Unlock()
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Errorf("subtitle index %d: %v", f.ID, err)
		}
	}
}

// background extracts f as background work and waits for it. It returns
// proc.ErrYielded if playback stopped it, and context.Canceled if a viewer's
// request took it over (extractNow).
func (s *Subs) background(f *store.File) error {
	key := embKey(f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.mu.Lock()
	e, ok := s.flight[key]
	if ok {
		// A viewer's request is extracting it already.
		s.mu.Unlock()
		<-e.done
		return e.err
	}
	e = s.startLocked(key, func() error { return s.runBackground(ctx, f) }, cancel)
	s.mu.Unlock()
	<-e.done
	return e.err
}

func (s *Subs) runBackground(ctx context.Context, f *store.File) error {
	for !s.canRun(f) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(bgPoll):
		}
	}
	release, err := proc.AcquireDisk(ctx)
	if err != nil {
		return err
	}
	defer release()
	if !s.canRun(f) { // playback started while waiting for the slot
		return proc.ErrYielded
	}
	return s.extractAll(ctx, f, func() bool { return !s.canRun(f) })
}
