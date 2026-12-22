package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Opening a title for a moment on a full SSD evicts nothing; staying does.
func TestEvictsOnceTitleStaysOpen(t *testing.T) {
	for _, tc := range []struct {
		name   string
		settle time.Duration
		stays  bool
	}{{"closed early", time.Hour, false}, {"stays open", time.Millisecond, true}} {
		t.Run(tc.name, func(t *testing.T) {
			c, st, item := testCache(t, 1)
			c.settle = tc.settle
			old := addFile(t, st, item, "/m/Heat/old.mkv", 4096)
			oldCopy := filepath.Join(c.Dir(), "1.mkv")
			if err := os.WriteFile(oldCopy, make([]byte, 4096), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := st.DB().Exec(`INSERT INTO cache_entries(file_id,path,size,src_mtime,added_at,last_access) VALUES(?,?,?,?,1,1)`, old.ID, oldCopy, old.Size, old.Mtime); err != nil {
				t.Fatal(err)
			}
			c.reconcile()
			// The SSD is short of its reserve until the old copy goes.
			c.disk = func(string) (int64, int64, bool) {
				if _, err := os.Stat(oldCopy); err == nil {
					return 1 << 30, 10 << 30, true
				}
				return 5 << 30, 10 << 30, true
			}
			src := filepath.Join(t.TempDir(), "new.mkv")
			if err := os.WriteFile(src, make([]byte, 4096), 0o600); err != nil {
				t.Fatal(err)
			}
			f := addFile(t, st, item, src, 4096)
			ended := make(chan struct{})
			wait := func(what string, ok func() bool) {
				t.Helper()
				for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
					if time.Now().After(end) {
						t.Fatalf("%s: %+v", what, c.Status())
					}
				}
			}
			c.RequestPlayback(f, ended)
			if tc.stays {
				wait("not cached", func() bool { return c.IsCached(f.ID) })
				if c.IsCached(old.ID) {
					t.Fatal("old copy not evicted")
				}
				return
			}
			_, tmp := c.copyPaths(f)
			wait("copy not waiting", func() bool { _, err := os.Stat(tmp); return err == nil })
			close(ended)
			if !c.CancelPreview(f.ID, ended) {
				t.Fatal("nothing to cancel")
			}
			wait("copy not stopped", func() bool { return c.Status().Current == nil })
			if !c.IsCached(old.ID) || c.IsCached(f.ID) || c.Status().LastError != "" {
				t.Fatalf("after a short look: %+v", c.Status())
			}
			if _, err := os.Stat(tmp); !os.IsNotExist(err) {
				t.Fatal("part file left behind")
			}
		})
	}
}
