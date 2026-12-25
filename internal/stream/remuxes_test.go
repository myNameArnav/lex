package stream

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"lex/internal/store"
)

func TestRemuxesAreCapped(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	jobs := []*Job{}
	start := func(uid int64, n int) error {
		s, err := m.Open(&Session{ID: fmt.Sprintf("s-%d-%d", uid, n), UserID: uid, ItemID: 1})
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.AttachJob(s, 1, false, func() (*Job, error) {
			j := &Job{done: make(chan struct{}), cancel: func() {}, Params: Params{VideoCopy: true}}
			jobs = append(jobs, j)
			return j, nil
		})
		return err
	}
	for n := range remuxesPerUser {
		if err := start(1, n); err != nil {
			t.Fatalf("remux %d: %v", n, err)
		}
	}
	if err := start(1, 100); !errors.Is(err, ErrRemuxLimit) {
		t.Fatalf("over the user's cap: %v", err)
	}
	for n := range remuxesTotal - remuxesPerUser {
		if err := start(2, n); err != nil {
			t.Fatalf("another user's remux %d: %v", n, err)
		}
	}
	if err := start(3, 0); !errors.Is(err, ErrRemuxLimit) {
		t.Fatalf("over the server's cap: %v", err)
	}
	// A job that ends frees its slot.
	close(jobs[0].done)
	deadline := time.Now().Add(5 * time.Second)
	for err := start(3, 0); err != nil; err = start(3, 0) {
		if time.Now().After(deadline) {
			t.Fatalf("after one ended: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A seek at the cap replaces the session's own remux.
func TestRemuxSeekAtCap(t *testing.T) {
	m := &Manager{m: map[string]*Session{}}
	var last *Session
	attach := func(s *Session) error {
		_, err := m.AttachJob(s, 1, false, func() (*Job, error) {
			done := make(chan struct{})
			ctx, cancel := context.WithCancel(context.Background())
			go func() { <-ctx.Done(); close(done) }()
			return &Job{done: done, cancel: cancel, Params: Params{VideoCopy: true}}, nil
		})
		return err
	}
	for n := range remuxesPerUser {
		last, _ = m.Open(&Session{ID: fmt.Sprint("s-", n), UserID: 1, ItemID: 1})
		if err := attach(last); err != nil {
			t.Fatal(err)
		}
	}
	for range 5 {
		if err := attach(last); err != nil {
			t.Fatalf("seek: %v", err)
		}
	}
}

func TestHLSRemuxCapIsShared_FFmpeg(t *testing.T) {
	f := hlsTestFile(t)
	h := newTestHLS(t)
	for n := range remuxesPerUser {
		h.Remuxes.Acquire(fmt.Sprint("mse:other:", n), 7)
	}
	p := Params{FileID: 1, SessionID: "capped", UserID: 7, VideoCopy: true, AudioCopy: true, Audio: 1, Burn: -1}
	segment := func() error {
		_, err := h.Segment(context.Background(), store.DefaultConfig(), FFInfo{}, f, p, 0, 0)
		return err
	}
	if err := segment(); !errors.Is(err, ErrRemuxLimit) {
		t.Fatalf("over the cap: %v", err)
	}
	h.Remuxes.Release("mse:other:0")
	if err := segment(); err != nil {
		t.Fatalf("after a slot was freed: %v", err)
	}
}
