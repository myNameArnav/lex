package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"lex/internal/store"
	"lex/internal/stream"
)

// Play links let a media player outside the browser (mpv, VLC, ...) fetch a
// file and its subtitles. Such a player sends no cookie, so the URL carries
// the authority instead: the signing session's device id (d), an expiry (e)
// and an HMAC (s) over the file id and expiry, keyed by that session's
// stored token hash. Only the server knows the hash, and signing the device
// out deletes it, which revokes every link it signed.
const playLinkTTL = 24 * time.Hour

func playSig(key string, fileID, exp int64) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte("lex play link\x00" + strconv.FormatInt(fileID, 10) + "\x00" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// playLink answers POST /api/files/{id}/link with the query string that
// authorises the file's direct and subtitle URLs for playLinkTTL.
func (s *Server) playLink(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	// The player would be refused later, with nothing to say why.
	if stream.OverRemoteLimit(s.St.Config(), f.Info, s.remote(r)) {
		writeErr(w, http.StatusForbidden, "This file is over the limit for streaming away from home")
		return
	}
	tok := s.token(r)
	if tok == "" {
		writeErr(w, http.StatusUnauthorized, "not signed in")
		return
	}
	exp := time.Now().Add(playLinkTTL).Unix()
	key := store.TokenKey(tok)
	writeJSON(w, playLinkResp{
		Query:   "d=" + store.DeviceID(tok) + "&e=" + strconv.FormatInt(exp, 10) + "&s=" + playSig(key, f.ID, exp),
		Expires: exp,
	})
}

type playLinkResp struct {
	// Query is appended to /api/files/{id}/direct/{name} and
	// /api/files/{id}/subs/{idx}.
	Query   string `json:"query"`
	Expires int64  `json:"expires"`
}

// linkUser is the user a signed play link in r's query speaks for, or nil.
func (s *Server) linkUser(r *http.Request) *store.User {
	q := r.URL.Query()
	d, sig := q.Get("d"), q.Get("s")
	exp, err := strconv.ParseInt(q.Get("e"), 10, 64)
	if d == "" || sig == "" || err != nil || time.Now().Unix() > exp || exp > time.Now().Add(playLinkTTL+time.Minute).Unix() {
		return nil
	}
	fileID, err := pathID(r, "id")
	if err != nil {
		return nil
	}
	keys, users, err := s.St.DeviceKeys(d)
	if err != nil {
		return nil
	}
	for i, k := range keys {
		if hmac.Equal([]byte(playSig(k, fileID, exp)), []byte(sig)) {
			if u, err := s.St.User(users[i]); err == nil {
				return u
			}
		}
	}
	return nil
}

// linkAuth is auth for the routes a play link reaches: a signed-in request,
// or one carrying a valid link for the {id} file.
func (s *Server) linkAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.St.TokenUser(s.token(r))
		if err != nil || u == nil {
			u = s.linkUser(r)
		}
		if u == nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}
