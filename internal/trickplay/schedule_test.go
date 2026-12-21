package trickplay

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/proc"
	"lex/internal/quiet"
	"lex/internal/store"
)

func TestScheduleChangePausesCurrentPreview(t *testing.T) {
	for _, stage := range []string{"waiting for disk", "decoding"} {
		t.Run(stage, func(t *testing.T) {
			st, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			dir := t.TempDir()
			fake := filepath.Join(dir, "ffmpeg")
			if err := os.WriteFile(fake, []byte("#!/bin/sh\ntouch \"$0.started\"\nexec sleep 15\n"), 0755); err != nil {
				t.Fatal(err)
			}
			g := New(st, logx.New(10, false), fake, dir)
			g.Gate = &quiet.Gate{Settings: func() quiet.Settings { return st.Config().Quiet() }}
			f := &store.File{ID: 1, Duration: 3600, Path: "movie.mkv", Info: &store.MediaInfo{Streams: []store.Stream{{Type: "video"}}}}
			marker := fake + ".started"
			if stage == "waiting for disk" {
				release, err := proc.AcquireDisk(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				defer release()
				marker = filepath.Join(g.fileDir(f)+".tmp", paramsFile)
			}
			done := make(chan error, 1)
			go func() { done <- g.generate(f, false) }()
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("preview exited early: %v", err)
				case <-time.After(10 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					t.Fatal("preview never started")
				}
			}
			if _, err := st.UpdateConfig(func(c *store.Config) error {
				now := time.Now().UTC()
				c.QuietHours, c.QuietWhenIdle, c.QuietTimezone = true, false, "UTC"
				c.QuietStart, c.QuietEnd = now.Add(time.Hour).Format("15:04"), now.Add(2*time.Hour).Format("15:04")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			g.ScheduleChanged()
			select {
			case err := <-done:
				if err != errPaused {
					t.Fatalf("got %v, want pause", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("schedule change did not interrupt preview")
			}
		})
	}
}
