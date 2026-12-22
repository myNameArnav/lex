package api

import (
	"math/rand/v2"
	"net/http"
	"os"

	"lex/internal/store"
)

// A hard drive that went to sleep takes seconds to spin up. The page of a
// title asks for that ahead of time, so the drive is ready by the time
// someone presses Play. Only opening the page does: details fetched ahead
// while the pointer rests on a poster mustn't wake it.

// maxWakes bounds the reads waiting for a drive. One that hangs (a network
// share that went away) then holds a few goroutines, not one per visit.
const maxWakes = 4

// wakeFile reads a little of a file's original in the background, unless
// playback would read the SSD copy.
func (s *Server) wakeFile(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	waking := s.wakeDrive(f)
	writeJSON(w, map[string]bool{"waking": waking})
}

func (s *Server) wakeDrive(f *store.File) bool {
	if s.Cache.Peek(f) != f.Path {
		return false
	}
	select {
	case s.wakes <- struct{}{}:
	default:
		return false
	}
	read := s.wakeRead
	go func() {
		defer func() { <-s.wakes }()
		// Playing it reports a file that can't be read.
		_ = read(f.Path)
	}()
	return true
}

// readAnywhere reads a few bytes at a random place in a file. The same place
// each time (its header, say) would come from memory after the first read and
// leave the drive asleep.
func readAnywhere(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return err
	}
	_, err = f.ReadAt(make([]byte, 1), rand.Int64N(st.Size()))
	return err
}
