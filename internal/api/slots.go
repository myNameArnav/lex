package api

import (
	"net/http"

	"lex/internal/stream"
)

// The transcode limit (Settings › Transcoding) lets only so many videos be
// converted at once. A plan that needs a transcode while every slot is held
// for other viewers answers with "wait" instead of opening the session; the
// player then waits on /api/playback/slots and plans again once one frees.

// slotsView is the state of the transcode slots as one session sees them.
type slotsView struct {
	Free  bool `json:"free"`  // a transcode for this session would start now
	Used  int  `json:"used"`  // slots held for other sessions and Live TV
	Limit int  `json:"limit"` // 0: no limit
	// Holders says who holds the slots, for admins only: viewers don't see
	// what others watch.
	Holders []slotHolder `json:"holders,omitempty"`
}

type slotHolder struct {
	// SessionID is the playback session holding the slot (the dashboard's
	// Stop ends it); "" for a Live TV channel converted for its viewers.
	SessionID string `json:"sessionId,omitempty"`
	User      string `json:"user,omitempty"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
}

// slots answers GET /api/playback/slots?session=<id>.
func (s *Server) slots(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.slotsFor(r.URL.Query().Get("session"), userOf(r).IsAdmin))
}

func (s *Server) slotsFor(sid string, admin bool) slotsView {
	limit := s.St.Config().MaxTranscodes
	v := slotsView{Free: !s.Sess.Slots.Busy(sid, limit), Limit: limit}
	seen := map[string]bool{}
	for _, owner := range s.Sess.Slots.Owners() {
		id := stream.SlotSession(owner)
		if sid != "" && id == sid {
			continue
		}
		v.Used++
		if !admin || (id != "" && seen[id]) {
			continue
		}
		seen[id] = true
		h := slotHolder{Title: "Live TV channel"}
		if id != "" {
			h = slotHolder{SessionID: id, Title: "A video"}
			if sess := s.Sess.Get(id); sess != nil {
				h.User, h.Title, h.Subtitle = sess.UserName, sess.Title, sess.Subtitle
			}
		}
		v.Holders = append(v.Holders, h)
	}
	return v
}
