package api

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"lex/internal/stream"
)

// download sends the original file for keeping, under the name in the URL.
// Unlike direct it opens no playback session: saving a film isn't watching
// it. The browser sends its sign-in cookie, so an interrupted download can
// go on for as long as the viewer stays signed in. The ETag names this
// version of the file wherever it is read from: a download that goes on
// after the file was replaced starts over (If-Range) instead of joining two.
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	if stream.OverRemoteLimit(s.St.Config(), f.Info, s.remote(r)) {
		writeErr(w, 403, "this file is over the remote streaming limit")
		return
	}
	fh, err := os.Open(s.Cache.Peek(f))
	if err != nil {
		writeErr(w, 404, "file missing on disk")
		return
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		writeErr(w, 404, "file missing on disk")
		return
	}
	ct := directTypes[strings.ToLower(filepath.Ext(f.Path))]
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": r.PathValue("name")}))
	w.Header().Set("Cache-Control", "private, no-transform")
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d-%d"`, f.ID, st.Size(), f.Mtime))
	http.ServeContent(w, r, "", st.ModTime(), fh)
}
