package library

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Title pages and subtitle requests look for sidecar subtitles next to the
// video (ExternalSubs). Reading the media folder for each one meant going
// to the hard drive, and waiting for it to spin up, when its directory
// blocks had left memory. The listing is kept instead and reused while the
// folder's mtime is unchanged: adding, removing or renaming an entry
// changes it, so a check costs one stat of the folder. That stat can itself
// wait for the drive once the kernel has dropped the folder's inode, which
// happens often on a machine short of memory.

// dirEnt is the part of a directory entry ExternalSubs uses.
type dirEnt struct {
	name string
	dir  bool
}

func (e dirEnt) Name() string { return e.name }
func (e dirEnt) IsDir() bool  { return e.dir }

type dirListing struct {
	mtime time.Time
	ents  []dirEnt
}

const (
	// dirCacheMax bounds the listings kept (one per folder with a video
	// someone looked at); past it the cache starts over.
	dirCacheMax = 4096
	// dirSettle: a listing of a folder modified this recently isn't kept,
	// since another change in the same mtime tick wouldn't show (FAT-style
	// filesystems have 2 s mtimes).
	dirSettle = 3 * time.Second
)

var dirCache = struct {
	sync.Mutex
	m      map[string]dirListing
	checks map[string]*dirCheck
}{m: map[string]dirListing{}, checks: map[string]*dirCheck{}}

// dirCheckWait is how long a title page waits for the check of a folder it
// already has a listing of. A drive that's awake answers in well under this;
// one that sleeps takes seconds, so the kept listing is used meanwhile and
// the check, once it finishes, corrects it for the next request.
const dirCheckWait = 150 * time.Millisecond

// dirCheck is one read of a folder in progress; ents and err are set before
// done closes.
type dirCheck struct {
	done chan struct{}
	ents []dirEnt
	err  error
}

// readDirCached lists dir, reusing the last listing while its mtime holds or
// while the drive is too slow to say.
func readDirCached(dir string) ([]dirEnt, error) {
	return readDirWithin(dir, dirCheckWait, refreshDir)
}

func readDirWithin(dir string, wait time.Duration, refresh func(string) ([]dirEnt, error)) ([]dirEnt, error) {
	dirCache.Lock()
	kept, ok := dirCache.m[dir]
	// One check per folder at a time: requests during a spin-up share it.
	c := dirCache.checks[dir]
	if c == nil {
		c = &dirCheck{done: make(chan struct{})}
		dirCache.checks[dir] = c
		go func() {
			c.ents, c.err = refresh(dir)
			dirCache.Lock()
			delete(dirCache.checks, dir)
			dirCache.Unlock()
			close(c.done)
		}()
	}
	dirCache.Unlock()
	if !ok {
		<-c.done
		return c.ents, c.err
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-c.done:
		return c.ents, c.err
	case <-t.C:
		return kept.ents, nil
	}
}

// refreshDir lists dir from disk unless its mtime still matches the kept
// listing.
func refreshDir(dir string) ([]dirEnt, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	mtime := st.ModTime()
	dirCache.Lock()
	l, ok := dirCache.m[dir]
	dirCache.Unlock()
	if ok && l.mtime.Equal(mtime) {
		return l.ents, nil
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	ents := make([]dirEnt, len(des))
	for i, d := range des {
		ents[i] = dirEnt{d.Name(), d.IsDir()}
	}
	if time.Since(mtime) >= dirSettle {
		dirCache.Lock()
		if len(dirCache.m) >= dirCacheMax {
			dirCache.m = map[string]dirListing{}
		}
		dirCache.m[dir] = dirListing{mtime, ents}
		dirCache.Unlock()
	}
	return ents, nil
}

// warmDir keeps dir's listing ahead of the first title page that needs it.
// Scans call it for each folder with a video: they have just read the
// folder, so its blocks are in memory and the drive is awake, while after a
// restart the first visit would otherwise wait for a spin-up.
func warmDir(dir string) {
	dirCache.Lock()
	full := len(dirCache.m) >= dirCacheMax
	dirCache.Unlock()
	if full {
		return
	}
	ents, err := refreshDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.dir && strings.EqualFold(e.name, "subs") {
			refreshDir(filepath.Join(dir, e.name))
		}
	}
}
