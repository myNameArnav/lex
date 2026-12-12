package library

import (
	"os"
	"sync"
	"time"
)

// Title pages and subtitle requests look for sidecar subtitles next to the
// video (ExternalSubs). Reading the media folder for each one meant going
// to the hard drive, and waiting for it to spin up, when its directory
// blocks had left memory. The listing is kept instead and reused while the
// folder's mtime is unchanged: adding, removing or renaming an entry
// changes it, so a check costs one stat of the folder.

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
	m map[string]dirListing
}{m: map[string]dirListing{}}

// readDirCached lists dir, reusing the last listing while its mtime holds.
func readDirCached(dir string) ([]dirEnt, error) {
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
