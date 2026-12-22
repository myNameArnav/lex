package api

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lex/internal/cache"
)

func TestWakeFile(t *testing.T) {
	f := newAccessFixture(t)
	reads := make(chan string, maxWakes+1)
	hang := make(chan struct{})
	f.s.wakeRead = func(path string) error { reads <- path; <-hang; return nil }
	wake := func(token string, id int64) (int, string) {
		t.Helper()
		return f.do(t, token, "POST", fmt.Sprintf("/api/files/%d/wake", id), "")
	}

	if code, _ := wake(f.kid, f.privateMovieFile); code != 404 {
		t.Errorf("a file the user can't see: %d, want 404", code)
	}
	// Answers while the drive is still spinning up.
	file, err := f.s.St.File(f.familyMovieFile)
	if err != nil {
		t.Fatal(err)
	}
	for range maxWakes {
		if code, body := wake(f.kid, file.ID); code != 200 || body != `{"waking":true}`+"\n" {
			t.Fatalf("wake: %d %q", code, body)
		}
		select {
		case p := <-reads:
			if p != file.Path {
				t.Fatalf("read %s, want %s", p, file.Path)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the original wasn't read")
		}
	}
	// A drive that never answers doesn't collect more reads.
	if code, body := wake(f.kid, file.ID); code != 200 || body != `{"waking":false}`+"\n" {
		t.Errorf("past the limit: %d %q", code, body)
	}
	close(hang)
	for deadline := time.Now().Add(5 * time.Second); len(f.s.wakes) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("finished reads still count")
		}
	}
	if len(reads) != 0 {
		t.Error("the refused wake read the file")
	}
}

// Playback reads the SSD copy, so the hard drive can sleep on.
func TestWakeSkipsCachedFile(t *testing.T) {
	f := newAccessFixture(t)
	f.s.wakeRead = func(path string) error { t.Errorf("read %s", path); return nil }
	file, err := f.s.St.File(f.familyMovieFile)
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.s.St.Config()
	cfg.CacheEnabled = true
	if _, err := f.s.St.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(f.s.Cache.Dir(), fmt.Sprintf("%d.mp4", file.ID))
	if err := os.WriteFile(copied, make([]byte, file.Size), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.St.DB().Exec(`INSERT INTO cache_entries(file_id,path,size,src_mtime,added_at,last_access) VALUES(?,?,?,?,1,1)`,
		file.ID, copied, file.Size, file.Mtime); err != nil {
		t.Fatal(err)
	}
	f.s.Cache = cache.New(f.s.St, f.s.Log, f.s.DataDir) // finds the copy
	if !f.s.Cache.IsCached(file.ID) {
		t.Fatal("the copy wasn't found")
	}
	code, body := f.do(t, f.kid, "POST", fmt.Sprintf("/api/files/%d/wake", file.ID), "")
	if code != 200 || body != `{"waking":false}`+"\n" {
		t.Errorf("%d %q", code, body)
	}
}

func TestReadAnywhere(t *testing.T) {
	dir := t.TempDir()
	for name, size := range map[string]int{"empty": 0, "one": 1, "more": 10000} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := readAnywhere(p); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if readAnywhere(filepath.Join(dir, "gone")) == nil {
		t.Error("a missing file: no error")
	}
}
