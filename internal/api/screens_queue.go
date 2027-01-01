package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"lex/internal/screens"
	"lex/internal/store"
	"lex/internal/stream"
)

// What a TV shows around a title: a picture, chapters to skip to, and the
// title after it. A player that takes a queue can go on to that by itself.
// It is then on the original file for a moment, until it is sent a plan.

// screenNearEnd is how close to the end, in seconds, a title counts as over
// when the TV goes on to the next.
const screenNearEnd = 3

// hides reports whether what happens in it mustn't be given away.
func hides(req screenReq, it *store.Item) bool {
	return req.HideSpoilers && it.Kind == "episode" && (it.UserData == nil || !it.UserData.Played)
}

// follows returns the title after cur, or nil, and the queue that is left once
// it plays. Titles of the queue that are gone by then are passed over.
func (p *screenPlay) follows(req screenReq, cur *openedPlan) (*store.Item, []int64) {
	if cur.file.Extra != "" {
		return nil, nil
	}
	if req.Queue == nil {
		if cur.item.Kind != "episode" {
			return nil, nil
		}
		_, next, _ := p.s.St.AdjacentEpisodes(cur.item, p.user)
		return next, nil
	}
	for i, id := range req.Queue {
		it, err := p.s.St.ItemForUser(id, p.user)
		if err != nil {
			continue
		}
		if files, err := p.s.St.ItemFiles(id); err == nil && len(files) > 0 {
			return it, req.Queue[i+1:]
		}
	}
	return nil, nil
}

// nextNameLocked is what the remote calls the title after cur: the episode's
// number, with its show if that is another one.
func (p *screenPlay) nextNameLocked() string {
	it := p.following
	switch {
	case it == nil:
		return ""
	case it.Kind != "episode":
		return it.Title
	case it.ShowID != p.cur.item.ShowID && it.ShowTitle != "":
		return it.ShowTitle + " " + episodeCode(it)
	}
	return episodeCode(it)
}

// address is where the TV gets a file or picture of an item from.
func (p *screenPlay) address(base, what string, item int64) string {
	return base + "/api/screens/" + what + "/" + strconv.FormatInt(item, 10) + "?k=" + p.key
}

// nextMedia is the title after cur, if the TV can play its original file.
func (p *screenPlay) nextMedia(cur *openedPlan, base string, formats screens.Formats) *screens.Next {
	p.mu.Lock()
	it, req := p.following, p.req
	p.mu.Unlock()
	if it == nil || p.dev.Key == "" || cur.file.Extra != "" {
		return nil
	}
	files, err := p.s.St.ItemFiles(it.ID)
	if err != nil || len(files) == 0 || files[0].Info == nil {
		return nil
	}
	v := files[0].Info.Video()
	if v == nil || !formats.PlaysVideo(v.Codec) || p.s.St.ScreenLimits(p.dev.ID).Refuses[screenVideoKind(files[0])] > 0 {
		return nil
	}
	title, sub := p.s.displayTitle(it)
	if hides(req, it) {
		sub, _, _ = strings.Cut(sub, " · ")
	}
	if sub != "" {
		title += " · " + sub
	}
	return &screens.Next{URL: p.address(base, "file", it.ID), Mime: videoMime(files[0].Path), Title: title, Art: p.address(base, "art", it.ID)}
}

// advancedAt takes note that the TV went on to the next title when it was
// at pos, and returns the position to save.
func (p *screenPlay) advancedAt(pos, duration float64) float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.advance = true
	if duration > 0 && pos >= duration-screenNearEnd {
		if p.conn.Asks() {
			p.alone = 0 // it finds out itself whether anyone is there
		}
		return duration
	}
	p.alone = 0 // someone chose to
	return pos
}

// screenChapters are the chapters of the file, with the intro and the credits
// as Lex knows them in place of the file's own.
func screenChapters(cur *openedPlan, hide bool) []screens.Chapter {
	const near = 3 // seconds between two marks of the same moment
	var out []screens.Chapter
	in, credits := skips(cur)
	if in != nil {
		out = append(out, screens.Chapter{Start: in.Start, End: in.End, Title: "Intro", Skip: "Skip intro"})
	}
	if credits != nil {
		out = append(out, screens.Chapter{Start: credits.Start, End: credits.End, Title: "Credits", Skip: "Skip credits"})
	}
	known := len(out)
	all, length := cur.file.Info.Chapters, cur.file.Info.Duration
	if len(all) < 2 {
		all = nil // one over the whole video says nothing
	}
	for i, c := range all {
		end := length
		if i+1 < len(all) {
			end = all[i+1].Start
		}
		for _, k := range out[:known] {
			if c.Start >= k.Start-near && c.Start < k.End {
				c.Start = k.End // what is left of it
			}
		}
		if end-c.Start <= near {
			continue
		}
		title := strings.TrimSpace(c.Title)
		if title == "" || hide {
			title = "Chapter " + strconv.Itoa(i+1)
		}
		out = append(out, screens.Chapter{Start: c.Start, End: end, Title: title})
	}
	slices.SortFunc(out, func(a, b screens.Chapter) int { return int((a.Start - b.Start) * 1000) })
	for i := range out[:max(0, len(out)-1)] {
		out[i].End = min(out[i].End, out[i+1].Start)
	}
	return out
}

// screenItem is the item a TV asks for with the key of what it plays, or nil
// after answering. The key opens that title and the one after it, while the
// login behind it is valid.
func (s *Server) screenItem(w http.ResponseWriter, r *http.Request) (*store.User, *store.Item, screenReq) {
	key := r.URL.Query().Get("k")
	id, err := pathID(r, "id")
	var p *screenPlay
	s.screens.mu.Lock()
	for _, x := range s.screens.plays {
		if key != "" && subtle.ConstantTimeCompare([]byte(x.key), []byte(key)) == 1 {
			p = x
		}
	}
	s.screens.mu.Unlock()
	if p == nil || p.over() {
		writeErr(w, 401, "not signed in")
		return nil, nil, screenReq{}
	}
	u, uerr := s.St.TokenUser(p.token)
	if uerr != nil || u == nil || u.ID != p.user || !s.mayPlayOnTV(u) {
		writeErr(w, 401, "not signed in")
		return nil, nil, screenReq{}
	}
	p.mu.Lock()
	req := p.req
	ok := err == nil && (id == req.ItemID || (p.cur != nil && id == p.cur.item.ID) || (p.following != nil && id == p.following.ID))
	p.mu.Unlock()
	if !ok {
		writeErr(w, 404, "not found")
		return nil, nil, req
	}
	it, err := s.St.ItemForUser(id, u.ID)
	if err != nil {
		notFoundOr500(w, err)
		return nil, nil, req
	}
	return u, it, req
}

// screenFile is the original file of an item, for a TV that went on to it.
func (s *Server) screenFile(w http.ResponseWriter, r *http.Request) {
	u, it, _ := s.screenItem(w, r)
	if it == nil {
		return
	}
	files, err := s.St.ItemFiles(it.ID)
	if err != nil || len(files) == 0 || !u.CanAccess(files[0].LibraryID) {
		writeErr(w, 404, "not found")
		return
	}
	f := files[0]
	if stream.OverRemoteLimit(s.St.Config(), f.Info, s.remote(r)) {
		writeErr(w, 403, "this file is over the remote streaming limit")
		return
	}
	fh, err := s.Cache.OpenPlayback(f)
	if err != nil {
		writeErr(w, 404, "file missing on disk")
		return
	}
	defer fh.Close()
	if ct, ok := directTypes[strings.ToLower(filepath.Ext(f.Path))]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, no-transform")
	http.ServeContent(w, r, "", fh.ModTime(), fh)
}

// screenArt is a wide picture of an item: of its show, if one of the episode
// would give something away.
func (s *Server) screenArt(w http.ResponseWriter, r *http.Request) {
	u, it, req := s.screenItem(w, r)
	if it == nil {
		return
	}
	id, kind := it.ID, "thumb"
	if hides(req, it) {
		id, kind = it.ShowID, "series"
	}
	r.SetPathValue("id", strconv.FormatInt(id, 10))
	r.SetPathValue("kind", kind)
	s.itemImage(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
}
