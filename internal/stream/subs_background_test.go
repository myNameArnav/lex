//go:build unix

package stream

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/store"
)

// slowFFmpeg writes a script that logs each run to <dir>/runs, fills every
// *.tmp output with a subtitle and then takes secs to finish.
func slowFFmpeg(t *testing.T, secs string) (bin, runs string) {
	t.Helper()
	dir := t.TempDir()
	bin, runs = filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "runs")
	script := "#!/bin/sh\necho run >> " + runs + "\nfor a in \"$@\"; do case \"$a\" in *.tmp) printf 'WEBVTT\\n\\n00:00:01.000 --> 00:00:02.000\\nhi\\n\\n' > \"$a\";; esac; done\nsleep " + secs + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, runs
}

func countRuns(runs string) int {
	b, _ := os.ReadFile(runs)
	return strings.Count(string(b), "run")
}

func subFile(id int64) *store.File {
	return &store.File{ID: id, Mtime: 1, Path: "/hdd/" + string(rune('a'+id)) + ".mkv", Info: &store.MediaInfo{Streams: []store.Stream{
		{Index: 2, Type: "subtitle", Codec: "subrip", TextSub: true},
	}}}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

var shortPollsOnce sync.Once

// shortPolls makes background extraction check playback often. Set once and
// never restored: a test's background goroutine may still read them as it
// winds down.
func shortPolls(t *testing.T) {
	shortPollsOnce.Do(func() { proc.YieldEvery, bgPoll = 20*time.Millisecond, 20*time.Millisecond })
}

// A background extraction reading the hard drive stops when playback
// starts, and runs again (to completion) once it ends.
func TestBackgroundSubsYieldToPlayback(t *testing.T) {
	shortPolls(t)
	bin, runs := slowFFmpeg(t, "0.5")
	s := NewSubs(t.TempDir(), bin, "ffprobe", logx.New(10, false))
	var busy atomic.Bool
	s.Busy = busy.Load
	f := subFile(1)
	s.Index([]*store.File{f})
	waitFor(t, "the first run", func() bool { return countRuns(runs) == 1 })
	busy.Store(true)
	time.Sleep(300 * time.Millisecond)
	if !s.Indexing(f.ID) {
		t.Fatal("dropped from the queue instead of waiting")
	}
	if s.Extracted(f, 2) {
		t.Fatal("finished on the hard drive during playback")
	}
	if n := countRuns(runs); n != 1 {
		t.Fatalf("%d runs during playback, want 1", n)
	}
	busy.Store(false)
	waitFor(t, "the redo", func() bool { return !s.Indexing(f.ID) })
	if !s.Extracted(f, 2) || countRuns(runs) != 2 {
		t.Fatalf("extracted=%v runs=%d, want true and 2", s.Extracted(f, 2), countRuns(runs))
	}
}

// During playback, a file read from the SSD cache is still extracted.
func TestBackgroundSubsRunFromCacheDuringPlayback(t *testing.T) {
	shortPolls(t)
	bin, _ := slowFFmpeg(t, "0")
	s := NewSubs(t.TempDir(), bin, "ffprobe", logx.New(10, false))
	s.Busy = func() bool { return true }
	s.Resolve = func(f *store.File) string { return "/ssd/copy.mkv" }
	f := subFile(2)
	s.Prefetch(f)
	waitFor(t, "extraction", func() bool { return s.Extracted(f, 2) })
}

// A viewer turning a track on doesn't wait for a background extraction
// held back by playback: it extracts at once.
func TestServeTakesOverBackground(t *testing.T) {
	shortPolls(t)
	bin, runs := slowFFmpeg(t, "0")
	s := NewSubs(t.TempDir(), bin, "ffprobe", logx.New(10, false))
	s.Busy = func() bool { return true } // background never gets to run
	f := subFile(3)
	s.Prefetch(f)
	waitFor(t, "queued", func() bool { return s.Indexing(f.ID) })
	path, data, err := s.Serve(t.Context(), f, 2, "vtt", 5*time.Second)
	if err != nil || data != nil || path == "" {
		t.Fatalf("Serve = %q, %q, %v", path, data, err)
	}
	if n := countRuns(runs); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
	waitFor(t, "the queue to drop it", func() bool { return !s.Indexing(f.ID) })
}

// Indexing reports whether f is waiting for (or in) background extraction.
func (s *Subs) Indexing(fileID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.indexQ[fileID]
	return ok
}
