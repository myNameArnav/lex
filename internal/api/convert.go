package api

import (
	"fmt"
	"net/http"
	"strconv"

	"lex/internal/store"
	"lex/internal/stream"
)

// minCopyKbps is the lowest picture bitrate a copy may have.
const minCopyKbps = 300

// wantedCopy checks which copy a request is about: kbps for the picture (0
// keeps it as it is) and the audio track, -1 for none. ok is false once it
// has answered itself.
func (s *Server) wantedCopy(w http.ResponseWriter, r *http.Request, f *store.File, kbps, audio int) (ok bool) {
	a := (*store.Stream)(nil)
	if f.Info != nil {
		a = f.Info.StreamByIndex(audio)
	}
	cfg := s.St.Config()
	switch {
	case f.Info == nil || f.Info.Video() == nil:
		writeErr(w, 409, "this file has no video to convert")
	case kbps != 0 && (kbps < minCopyKbps || kbps > stream.MaxTranscodeKbps), audio != -1 && (a == nil || a.Type != "audio" || a.External):
		writeErr(w, 400, "bad request")
	case stream.CopyOverLimit(cfg, f.Info, kbps, s.remote(r)):
		writeErr(w, 403, "this quality is over the remote streaming limit")
	default:
		return true
	}
	return false
}

// convert asks for a copy of a file that a phone can keep, and says how far
// it is. Apps ask again to follow it.
func (s *Server) convert(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	var req struct {
		Kbps  int `json:"kbps"`
		Audio int `json:"audio"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if !s.wantedCopy(w, r, f, req.Kbps, req.Audio) {
		return
	}
	cfg := s.St.Config()
	if s.Copies == nil || req.Kbps > 0 && !cfg.EnableTranscode || req.Kbps == 0 && !cfg.EnableRemux {
		writeErr(w, 409, "converting is turned off on this server")
		return
	}
	st, err := s.Copies.Want(f, req.Kbps, req.Audio, userOf(r).ID)
	if err != nil {
		s.Log.Warnf("offline copy: %v", err)
		writeErr(w, 500, "couldn't start the conversion")
		return
	}
	writeJSON(w, st)
}

// copyQuery reads which copy a request without a body is about.
func copyQuery(w http.ResponseWriter, r *http.Request) (kbps, audio int, ok bool) {
	q := r.URL.Query()
	kbps, err1 := strconv.Atoi(q.Get("kbps"))
	audio, err2 := strconv.Atoi(q.Get("audio"))
	if err1 != nil || err2 != nil {
		writeErr(w, 400, "bad request")
		return 0, 0, false
	}
	return kbps, audio, true
}

// converted sends a finished copy, like download sends the original.
func (s *Server) converted(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	kbps, audio, ok := copyQuery(w, r)
	if !ok || !s.wantedCopy(w, r, f, kbps, audio) {
		return
	}
	if s.Copies == nil {
		writeErr(w, 409, "not converted yet")
		return
	}
	fh, err := s.Copies.Open(f, kbps, audio, userOf(r).ID)
	if err != nil {
		// Not 404, which says that the file itself is gone.
		writeErr(w, 409, "not converted yet")
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		writeErr(w, 409, "not converted yet")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, no-transform")
	// A copy that was made again isn't the same to the byte.
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d-%d"`, f.ID, st.Size(), st.ModTime().UnixNano()))
	http.ServeContent(w, r, "", st.ModTime(), fh)
}

// dropConverted says that the app has its copy, or doesn't want it any more.
func (s *Server) dropConverted(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	kbps, audio, ok := copyQuery(w, r)
	if !ok {
		return
	}
	if s.Copies != nil {
		s.Copies.Done(f, kbps, audio, userOf(r).ID)
	}
	writeJSON(w, map[string]bool{"ok": true})
}
