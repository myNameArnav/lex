package api

import (
	"math"
	"net/http"
	"time"

	"lex/internal/stream"
)

// offlineProgress takes how far an app got in a downloaded title while it
// had no connection. It sends how long ago that was, not when, as a phone's
// clock can be wrong. Something newer on this server stays as it is.
func (s *Server) offlineProgress(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	var req struct {
		FileID   int64   `json:"fileId"`
		Position float64 `json:"position"` // seconds
		Watched  float64 `json:"watched"`  // seconds really played
		Ago      float64 `json:"ago"`      // seconds since
	}
	if err := readJSON(r, &req); err != nil || it.Kind != "movie" && it.Kind != "episode" ||
		!(req.Position >= 0) || !(req.Ago >= 0) || math.IsInf(req.Position, 0) || req.Ago > 10*365*24*3600 {
		writeErr(w, 400, "bad request")
		return
	}
	// The file's own length and credits, unless it was replaced since.
	dur, credits := it.Duration, 0.0
	if f, err := s.St.File(req.FileID); err == nil && f.ItemID == it.ID && f.Extra == "" {
		if f.Duration > 0 {
			dur = f.Duration
		}
		credits = s.creditsAt(f)
	}
	if dur > 0 {
		req.Position = min(req.Position, dur)
	}
	finished := stream.Finished(req.Position, dur, credits, req.Watched)
	applied := false
	if finished || req.Position >= stream.MinResume {
		var err error
		if applied, err = s.St.SaveOffline(userOf(r).ID, it.ID, req.Position, finished, time.Now().Add(-time.Duration(req.Ago*float64(time.Second))).Unix()); err != nil {
			writeErr(w, 500, "couldn't save your progress")
			return
		}
	}
	writeJSON(w, map[string]bool{"applied": applied})
}
