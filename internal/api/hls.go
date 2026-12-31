package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"lex/internal/store"
	"lex/internal/stream"
)

// keyAuth accepts the normal session cookie/token, or the per-playback
// stream key (native HLS players don't always send cookies, and a Cast
// receiver has none to send). The key only opens the media of the file its
// session plays, and only while the login that opened the session is
// valid. A request it authorises may come from the Cast receiver's page on
// another origin: it carries no cookie, so allowing every origin to read
// the response gives away nothing the URL doesn't already.
func (s *Server) keyAuth(next http.HandlerFunc) http.Handler {
	return s.mediaAuth(next, false)
}

// Subtitles are shared by Cast receivers and external players with signed links.
func (s *Server) subtitleAuth(next http.HandlerFunc) http.Handler {
	return s.mediaAuth(next, true)
}

func (s *Server) mediaAuth(next http.HandlerFunc, allowLink bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.St.TokenUser(s.token(r))
		if err != nil && r.URL.Query().Get("k") != "" {
			q := r.URL.Query()
			// The stream key is only as good as the login that opened the
			// session: signing out or a password reset revokes it too.
			uid, tok, fileID := s.Sess.KeyUser(q.Get("sid"), q.Get("k"))
			if id, perr := pathID(r, "id"); uid > 0 && perr == nil && id == fileID {
				if ku, kerr := s.St.TokenUser(tok); kerr == nil && ku.ID == uid {
					u, err = ku, nil
					corsMedia(w.Header())
				}
			}
		}
		if allowLink && (err != nil || u == nil) {
			u = s.linkUser(r)
			err = nil
		}
		if err != nil || u == nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

// corsMedia lets a page on another origin (the Cast receiver) read a media
// response authorised by its URL's stream key.
func corsMedia(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
}

// mediaPreflight answers the CORS preflight a Cast receiver may send before
// a ranged media request. It authorises nothing: the request that follows
// still needs its stream key.
func mediaPreflight(w http.ResponseWriter, r *http.Request) {
	corsMedia(w.Header())
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD")
	w.Header().Set("Access-Control-Allow-Headers", "Range")
	w.Header().Set("Access-Control-Max-Age", "3600")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) hlsFile(w http.ResponseWriter, r *http.Request) (*store.File, stream.Params, bool) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return nil, stream.Params{}, false
	}
	if f.Info == nil {
		writeErr(w, 404, "not found")
		return nil, stream.Params{}, false
	}
	p := stream.ParseParams(f.ID, r.URL.Query())
	stream.LimitParams(&p, s.St.Config(), f.Info, s.remote(r))
	return f, p, true
}

func (s *Server) hlsPlaylist(w http.ResponseWriter, r *http.Request) {
	f, p, ok := s.hlsFile(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	q.Del("t")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(s.HLS.Playlist(f, p, q)))
}

// hlsMaster wraps the media playlist in a multivariant playlist that names
// its codecs (stream.MasterPlaylist), for the Cast receiver.
func (s *Server) hlsMaster(w http.ResponseWriter, r *http.Request) {
	f, p, ok := s.hlsFile(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(stream.MasterPlaylist(s.St.Config(), f, p, "index.m3u8?"+r.URL.Query().Encode())))
}

func (s *Server) hlsSegment(w http.ResponseWriter, r *http.Request) {
	f, p, ok := s.hlsFile(w, r)
	if !ok {
		return
	}
	cfg := s.St.Config()
	if !p.VideoCopy && !cfg.EnableTranscode {
		writeErr(w, 403, "transcoding is disabled")
		return
	}
	n := -1 // init segment
	ctype := "video/mp4"
	if name := r.PathValue("n"); name != "" {
		ext := ".ts"
		if strings.HasSuffix(name, ".m4s") {
			ext = ".m4s"
		} else {
			ctype = "video/mp2t"
		}
		v, err := strconv.Atoi(strings.TrimSuffix(name, ext))
		if err != nil || v < 0 {
			writeErr(w, 400, "bad segment")
			return
		}
		n = v
	}
	if p.SessionID == "" {
		writeErr(w, 400, "missing session")
		return
	}
	method := "remux"
	if !p.VideoCopy {
		method = "transcode"
	}
	sess, err := s.sessionFor(r, f, p.SessionID, method)
	if err != nil {
		writeSessionErr(w, err)
		return
	}
	s.Sess.Touch(sess, 1)
	defer s.Sess.Touch(sess, -1)
	p.UserID = sess.UserID
	p.HW = cfg.HWDecode && s.FF.HEVCHWDecode
	p.Input = s.Cache.Resolve(f)
	if !s.FF.V4L2Device && cfg.VideoEncoder == "h264_v4l2m2m" {
		cfg.VideoEncoder = "libx264"
	}
	path, err := s.HLS.Segment(r.Context(), cfg, s.FF, f, p, n, cfg.FFmpegNice)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		if errors.Is(err, stream.ErrLimit) || errors.Is(err, stream.ErrRemuxLimit) {
			writeErr(w, 503, err.Error())
			return
		}
		s.Log.Warnf("hls %s seg %d: %v", f.Path, n, err)
		writeErr(w, 500, "couldn't convert this part of the video; the server log has the details")
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=300")
	cw := &countingWriter{ResponseWriter: w, n: func(n int) { s.Sess.AddBytes(sess, n) }}
	http.ServeFile(cw, r, path)
}
