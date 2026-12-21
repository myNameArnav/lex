//go:build linux

package watch

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// What a folder's watch reports: entries created, written, moved or
// deleted in it (a write re-arms the debounce until the copy is done),
// and the folder itself going away.
const watchMask = unix.IN_CREATE | unix.IN_CLOSE_WRITE | unix.IN_MODIFY | unix.IN_MOVED_TO | unix.IN_MOVED_FROM |
	unix.IN_DELETE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_EXCL_UNLINK

// sys is one inotify instance with a watch on every library folder.
type sys struct {
	mu     sync.Mutex
	f      *os.File
	fd     int
	dirs   map[int32]string // watch descriptor -> folder
	libs   []Lib            // the libraries watched
	budget int              // watches this instance may add
}

// remoteFS are filesystems whose changes made elsewhere (another machine,
// a FUSE daemon's own backend) inotify doesn't see.
var remoteFS = map[uint32]string{
	0x6969:     "NFS",
	0x517b:     "SMB",
	0xff534d42: "SMB",
	0xfe534d42: "SMB",
	0x65735546: "FUSE",
	0x01021997: "9p",
	0x00c36400: "Ceph",
	0x5346414f: "AFS",
	0x73757245: "Coda",
}

// watchBudget is how many folders Lex watches at most: a quarter of the
// per-user limit, which every program run by the same user shares.
var watchBudget = func() int {
	b, err := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
	if err != nil {
		return 2048
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 2048
	}
	return min(max(n/4, 256), 250000)
}

// rebuild replaces the watches with ones for libs and reports each
// library's state.
func (w *Watcher) rebuild(libs []Lib) map[int64]State {
	w.sys.close()
	states := map[int64]State{}
	if len(libs) == 0 {
		return states
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		for _, l := range libs {
			states[l.ID] = State{Reason: "Folder watching isn't available: " + err.Error()}
		}
		return states
	}
	s := &w.sys
	s.mu.Lock()
	// Non-blocking, so the runtime's poller waits for events and Close
	// ends a pending Read.
	s.f, s.fd = os.NewFile(uintptr(fd), "inotify"), fd
	s.dirs = map[int32]string{}
	s.budget = watchBudget()
	for _, l := range libs {
		st := s.watchLib(l)
		states[l.ID] = st
		if st.Watching {
			s.libs = append(s.libs, l)
		} else {
			w.log.Infof("library %d: not watching its folders (%s); the periodic scan picks up changes", l.ID, st.Reason)
		}
	}
	f, watched := s.f, s.libs
	s.mu.Unlock()
	if len(watched) == 0 {
		w.sys.close()
		return states
	}
	go w.read(f)
	return states
}

func (s *sys) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		s.f.Close()
	}
	s.f, s.fd, s.dirs, s.libs = nil, -1, nil, nil
}

// watchLib watches every folder of a library, or none: on a remote
// filesystem, past the budget, or when a watch can't be added. s.mu is held.
func (s *sys) watchLib(l Lib) State {
	var dirs []string
	for _, root := range l.Paths {
		var st unix.Statfs_t
		if err := unix.Statfs(root, &st); err != nil {
			return State{Reason: fmt.Sprintf("%s can't be read", root)}
		}
		if name, ok := remoteFS[uint32(st.Type)]; ok {
			return State{Reason: fmt.Sprintf("%s is on %s, which doesn't report changes", root, name)}
		}
		var err error
		if dirs, err = folders(root, dirs, s.budget+1); err != nil {
			return State{Reason: fmt.Sprintf("%s can't be read", root)}
		}
	}
	if len(s.dirs)+len(dirs) > s.budget {
		return State{Reason: fmt.Sprintf("more folders than the %d this server watches (a quarter of fs.inotify.max_user_watches)", s.budget)}
	}
	var added []int32 // watches this library added (not shared with another)
	for _, d := range dirs {
		wd, err := unix.InotifyAddWatch(s.fd, d, watchMask)
		if errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.ENOMEM) {
			// The user's limit is spent (other programs): give this
			// library's watches back rather than watch half of it.
			for _, wd := range added {
				unix.InotifyRmWatch(s.fd, uint32(wd))
				delete(s.dirs, wd)
			}
			return State{Reason: "the system's inotify watch limit is reached (fs.inotify.max_user_watches)"}
		}
		if err != nil {
			continue // unreadable or gone: the scan reports it
		}
		if _, shared := s.dirs[int32(wd)]; !shared {
			added = append(added, int32(wd))
		}
		s.dirs[int32(wd)] = d
	}
	return State{Watching: true, Folders: len(dirs)}
}

// folders appends root and the folders under it that the scanner walks,
// stopping past limit.
func folders(root string, dirs []string, limit int) ([]string, error) {
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			return fs.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		if p != root && skipDir(d.Name()) {
			return fs.SkipDir
		}
		dirs = append(dirs, p)
		if len(dirs) > limit {
			return fs.SkipAll
		}
		return nil
	})
	return dirs, err
}

// read handles f's events until it's closed.
func (w *Watcher) read(f *os.File) {
	buf := make([]byte, 64<<10)
	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			wd := int32(binary.NativeEndian.Uint32(buf[off:]))
			mask := binary.NativeEndian.Uint32(buf[off+4:])
			nameLen := int(binary.NativeEndian.Uint32(buf[off+12:]))
			off += unix.SizeofInotifyEvent
			name := ""
			if nameLen > 0 && off+nameLen <= n {
				name = strings.TrimRight(string(buf[off:off+nameLen]), "\x00")
			}
			off += nameLen
			w.event(f, wd, mask, name)
		}
	}
}

func (w *Watcher) event(f *os.File, wd int32, mask uint32, name string) {
	s := &w.sys
	s.mu.Lock()
	if s.f != f {
		s.mu.Unlock()
		return // from watches since replaced
	}
	if mask&unix.IN_Q_OVERFLOW != 0 {
		libs := s.libs
		s.mu.Unlock()
		w.log.Warnf("watch: too many changes at once; scanning the watched libraries")
		w.lost(libs)
		return
	}
	dir, ok := s.dirs[wd]
	if mask&unix.IN_IGNORED != 0 {
		delete(s.dirs, wd) // the folder is gone
	}
	if !ok {
		s.mu.Unlock()
		return
	}
	isDir := mask&unix.IN_ISDIR != 0
	path := dir
	if name != "" {
		path = filepath.Join(dir, name)
	}
	self := mask&(unix.IN_DELETE_SELF|unix.IN_MOVE_SELF) != 0
	if !self && !relevant(name, isDir) {
		s.mu.Unlock()
		return
	}
	// A folder created or moved in (a new show, a season): watch it and
	// the folders it already holds.
	if isDir && mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
		if dirs, err := folders(path, nil, s.budget); err == nil {
			for _, d := range dirs {
				if len(s.dirs) >= s.budget {
					break // the periodic scan covers the rest
				}
				if wd, err := unix.InotifyAddWatch(s.fd, d, watchMask); err == nil {
					s.dirs[int32(wd)] = d
				}
			}
		}
	}
	libs := s.libs
	ids := owners(libs, path)
	s.mu.Unlock()
	for _, id := range ids {
		// A rename can move watch history between two folders. Include
		// both sides in a full pass even when only the source was seen.
		var folder string
		if !self && mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) == 0 {
			for _, l := range libs {
				if l.ID == id {
					folder = titleFolder(l, path, isDir)
					break
				}
			}
		}
		w.changed(id, folder)
	}
}
