package api

import (
	"net/http"
	"time"
)

// syncOffline accepts only absolute values. A different account may own the
// session cookie by the time the browser comes back online.
func (s *Server) syncOffline(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID     int64   `json:"userId"`
		Watchlist  *bool   `json:"watchlist,omitempty"`
		FileID     int64   `json:"fileId,omitempty"`
		Position   float64 `json:"position,omitempty"`
		RecordedAt int64   `json:"recordedAt,omitempty"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	uid := userOf(r).ID
	if uid != req.UserID {
		writeErr(w, 409, "account changed")
		return
	}
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	if req.Watchlist != nil {
		if (it.Kind != "movie" && it.Kind != "show") || req.FileID != 0 || req.Position != 0 {
			writeErr(w, 400, "invalid watchlist change")
			return
		}
		if err := s.St.SetWatchlist(uid, it.ID, *req.Watchlist); err != nil {
			notFoundOr500(w, err)
			return
		}
	} else {
		// A lost heartbeat can restore a resume point. Only a live session
		// can count a play or mark an item watched.
		now := time.Now().Unix()
		if req.Position < 30 || req.RecordedAt < now-7*86400 || req.RecordedAt > now+60 {
			writeErr(w, 400, "invalid resume point")
			return
		}
		f, err := s.accessibleFile(userOf(r), req.FileID)
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		if f.ItemID != it.ID || f.Extra != "" || req.Position >= f.Duration {
			writeErr(w, 400, "invalid resume point")
			return
		}
		if err := s.St.RestoreProgress(uid, it.ID, req.Position, min(now, req.RecordedAt)); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}
