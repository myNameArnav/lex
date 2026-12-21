package cache

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lex/internal/store"
)

func TestPreviewOwnership(t *testing.T) {
	_, st, _ := testCache(t, 0)
	// Use a queue without a worker so all interleavings are deterministic.
	c := &Cache{st: st}
	f := &store.File{ID: 1, Size: 100}
	ended := make(chan struct{})
	c.RequestPlayback(f, ended)
	c.RequestPlayback(f, ended)
	close(ended)
	if c.CancelPreview(f.ID, make(chan struct{})) || !c.CancelPreview(f.ID, ended) || c.Pending(f.ID) {
		t.Fatal("re-plan lost preview ownership")
	}
	for _, reason := range []string{"playing", "manual", "next episode"} {
		owner := make(chan struct{})
		c.RequestPlayback(f, owner)
		if reason == "playing" {
			c.RequestPlayback(f, make(chan struct{}))
		} else {
			c.Request(f, reason)
		}
		close(owner)
		if c.CancelPreview(f.ID, owner) || !c.Pending(f.ID) {
			t.Fatalf("discarded shared job for %s", reason)
		}
		c.queue = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.current = &Job{FileID: 1, Size: 100, Done: 50, preview: ended}
	c.cancel = cancel
	if c.CancelPreview(1, ended) {
		t.Fatal("cancelled half-finished copy")
	}
	c.current.Done = 49
	if !c.CancelPreview(1, ended) || ctx.Err() == nil {
		t.Fatal("did not cancel early copy")
	}
	c.Request(f, "manual")
	if len(c.queue) != 1 || !c.Pending(1) {
		t.Fatal("lost retry during cancellation")
	}
}

// Run with -benchtime=1x. A viewer leaves 4 MiB into a rate-limited
// 32 MiB copy. Measure logical bytes copied, including discarded bytes.
func BenchmarkPreviewCopy(b *testing.B) {
	for _, leave := range []bool{true, false} {
		name := "complete"
		if leave {
			name = "leave"
		}
		b.Run(name, func(b *testing.B) {
			c, st, item := testCache(b, 0)
			cfg := st.Config()
			cfg.CacheSpeedMBs = 40
			if _, err := st.SaveConfig(cfg); err != nil {
				b.Fatal(err)
			}
			src := filepath.Join(b.TempDir(), "movie.mkv")
			const size = 32 << 20
			if err := os.WriteFile(src, make([]byte, size), 0600); err != nil {
				b.Fatal(err)
			}
			f := addFile(b, st, item, src, size)
			var copied int64
			for b.Loop() {
				ended := make(chan struct{})
				c.RequestPlayback(f, ended)
				var job *Job
				left := false
				deadline := time.Now().Add(10 * time.Second)
				for {
					c.mu.Lock()
					active := c.current
					if active != nil {
						job = active
					}
					ready := job != nil && job.Done >= 4<<20
					c.mu.Unlock()
					if active == nil && job != nil {
						break
					}
					if leave && !left && ready {
						close(ended)
						c.CancelPreview(f.ID, ended)
						left = true
					}
					if time.Now().After(deadline) {
						b.Fatal("cache worker timed out")
					}
					time.Sleep(time.Millisecond)
				}
				if job.Done < 4<<20 || (!leave && !c.IsCached(f.ID)) || c.Status().LastError != "" {
					b.Fatalf("unexpected copy result: %d, %s", job.Done, c.Status().LastError)
				}
				copied += job.Done
				c.Remove(f.ID)
			}
			b.ReportMetric(float64(copied)/float64(b.N)/(1<<20), "MiB/op")
		})
	}
}
