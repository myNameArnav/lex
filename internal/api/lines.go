package api

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"lex/internal/library"
	"lex/internal/store"
	"lex/internal/stream"
)

// Searching what's said in a title: its subtitles, line by line, so the
// viewer can jump to the moment someone says something. A show searches all
// its episodes.

const maxLineHits = 200

type lineHit struct {
	ItemID  int64   `json:"itemId"`
	Season  int     `json:"season,omitempty"`
	Episode int     `json:"episode,omitempty"`
	Title   string  `json:"title,omitempty"` // the episode's
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Text    string  `json:"text"`
	Match   [2]int  `json:"match"` // rune offsets of the match in Text
}

type linesResult struct {
	Hits    []lineHit `json:"hits"`
	Total   int       `json:"total"`   // matches, including those past the cap
	Titles  int       `json:"titles"`  // titles searched
	Pending int       `json:"pending"` // titles whose subtitles are still being read
	NoSubs  int       `json:"noSubs"`  // titles with no text subtitles
	Lang    string    `json:"lang,omitempty"`
}

// searchSubtitle picks the track to search: a full (not forced) text track
// in lang, else English, else any. Among equals, one that's ready to read
// (a sidecar, a download or already extracted) wins.
func (s *Server) searchSubtitle(f *store.File, lang string) *store.Stream {
	var subs []store.Stream
	if f.Info != nil {
		for _, st := range f.Info.Streams {
			if st.Type == "subtitle" {
				subs = append(subs, st)
			}
		}
	}
	subs = append(subs, library.ExternalSubs(f.Path)...)
	subs = append(subs, s.downloadedStreams(f.ID)...)
	for _, want := range []string{lang, "eng", ""} {
		var first *store.Stream
		for i := range subs {
			st := &subs[i]
			if !st.TextSub || st.Forced || (want != "" && st.Language != want) {
				continue
			}
			if st.External || s.Subs.Extracted(f, st.Index) {
				return st
			}
			if first == nil {
				first = st
			}
		}
		if first != nil {
			return first
		}
	}
	return nil
}

// subtitleCues reads track st of f. An embedded track that isn't extracted
// yet is extracted, waiting up to wait for it; meanwhile what's ready is
// returned with partial set. With wait 0 nothing is started.
func (s *Server) subtitleCues(ctx context.Context, f *store.File, st *store.Stream, wait time.Duration) (cues []stream.Cue, partial bool, err error) {
	var path string
	switch {
	case st.Index >= store.DownloadedSubBase:
		var d *store.DownloadedSub
		if d, err = s.St.DownloadedSub(int64(st.Index - store.DownloadedSubBase)); err == nil {
			path, err = s.Subs.GetFile(ctx, f, st.Index, d.Path)
		}
	case stream.IsExternal(st.Index):
		path, err = s.Subs.Get(ctx, f, st.Index)
	case wait == 0 && !s.Subs.Extracted(f, st.Index):
		return nil, true, nil
	default:
		var data []byte
		path, data, err = s.Subs.Serve(ctx, f, st.Index, "vtt", wait)
		if err == nil && data != nil {
			return stream.ParseVTT(data), true, nil
		}
	}
	if err != nil {
		return nil, false, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	return stream.ParseVTT(b), false, nil
}

// itemLines answers GET /api/items/{id}/lines?q=&lang=&file=: the subtitle
// lines of a movie, episode or whole show that contain q. With check=1 and
// no q it only counts the titles that have no text subtitles.
func (s *Server) itemLines(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	// check=1 with no q only counts the titles with no text subtitles, so
	// the dialog can say up front when there's nothing to search.
	check := q.Get("check") == "1" && q.Get("q") == ""
	m := stream.NewMatcher(q.Get("q"))
	if m == nil && !check {
		writeErr(w, 400, "q required")
		return
	}
	lang := q.Get("lang")
	res := linesResult{Hits: []lineHit{}}
	type title struct {
		it *store.Item
		f  *store.File
	}
	var titles []title
	show := it.Kind == "show"
	switch it.Kind {
	case "show":
		eps, err := s.St.ShowEpisodes(it.ID, userOf(r).ID)
		if err != nil {
			notFoundOr500(w, err)
			return
		}
		for _, e := range eps {
			if files, err := s.St.ItemFiles(e.ID); err == nil && len(files) > 0 {
				titles = append(titles, title{e, files[0]})
			}
		}
	case "movie", "episode":
		files, err := s.St.ItemFiles(it.ID)
		if err != nil || len(files) == 0 {
			writeErr(w, 404, "no media file for this item")
			return
		}
		f := files[0]
		want, _ := strconv.ParseInt(q.Get("file"), 10, 64)
		for _, x := range files {
			if x.ID == want {
				f = x
			}
		}
		titles = append(titles, title{it, f})
	default:
		writeErr(w, 400, "only movies, episodes and shows can be searched")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var toIndex []*store.File
	for _, t := range titles {
		res.Titles++
		st := s.searchSubtitle(t.f, lang)
		if st == nil {
			res.NoSubs++
			continue
		}
		if check {
			continue
		}
		if !show {
			res.Lang = st.Language
		}
		// One title is worth a short wait for its extraction; a show's
		// missing episodes are extracted one by one in the background.
		wait := 2 * time.Second
		if show {
			wait = 0
		}
		cues, partial, err := s.subtitleCues(ctx, t.f, st, wait)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.Log.Errorf("subtitle search %d/%d: %v", t.f.ID, st.Index, err)
			res.NoSubs++
			continue
		}
		if partial {
			res.Pending++
			if show {
				toIndex = append(toIndex, t.f)
			}
		}
		for _, c := range cues {
			a, b, ok := m.Find(c.Text)
			if !ok {
				continue
			}
			res.Total++
			if len(res.Hits) >= maxLineHits {
				continue
			}
			h := lineHit{ItemID: t.it.ID, Start: c.Start, End: c.End, Text: c.Text, Match: [2]int{a, b}}
			if show {
				h.Season, h.Episode, h.Title = t.it.Season, t.it.Episode, t.it.Title
			}
			res.Hits = append(res.Hits, h)
		}
	}
	if len(toIndex) > 0 {
		s.Subs.Index(toIndex)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
