package api

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// A cold season page requests several frames together. If the disk stalls,
// only the active extraction may keep running after the browser gets a reply.
func TestFrameQueueBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Server{thumbSem: make(chan struct{}, 1)}
		var started atomic.Int32
		release := make(chan struct{})
		start := time.Now()
		var requests sync.WaitGroup
		for range 12 {
			requests.Go(func() {
				err := s.waitForFrame(t.Context(), func() error {
					started.Add(1)
					<-release
					return nil
				})
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("slow frame returned %v", err)
				}
			})
		}
		requests.Wait()
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Errorf("waited %v for a batch of frames", elapsed)
		}
		if started.Load() != 1 || len(s.thumbSem) != 1 {
			t.Error("slow extraction must retain the only worker slot")
		}
		close(release)
		synctest.Wait()
		if started.Load() != 1 {
			t.Error("timed-out requests started more work")
		}
		if err := s.waitForFrame(t.Context(), func() error { return nil }); err != nil {
			t.Errorf("next frame after recovery: %v", err)
		}
	})
}

func TestFrameWaitCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Server{thumbSem: make(chan struct{}, 1)}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := s.waitForFrame(ctx, func() error {
			t.Error("started a cancelled extraction")
			return nil
		})
		if !errors.Is(err, context.Canceled) || len(s.thumbSem) != 0 {
			t.Errorf("cancelled request: %v, occupied slots: %d", err, len(s.thumbSem))
		}
	})
}
