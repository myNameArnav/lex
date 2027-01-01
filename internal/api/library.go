package api

import (
	"cmp"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"lex/internal/library"
	"lex/internal/store"
	"lex/internal/watch"
)

func (s *Server) libraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.St.Libraries()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	u := userOf(r)
	writeJSON(w, libraryViews(visibleLibraries(libs, u), u.IsAdmin))
}

// adminLibrary adds what the settings page shows about a library's folders.
type adminLibrary struct {
	store.Library
	// Elsewhere counts the files in this library's folders that another
	// library has (a file can only be in one): a library nested in another's
	// folder stays empty.
	Elsewhere []libraryShare `json:"elsewhere,omitempty"`
	// Watch is whether new files in its folders are picked up right away
	// (and why not); absent when folder watching is off.
	Watch *watch.State `json:"watch,omitempty"`
}

type libraryShare struct {
	Library string `json:"library"`
	Files   int    `json:"files"`
}

func (s *Server) adminLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.St.Libraries()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	out := make([]adminLibrary, 0, len(libs))
	for _, l := range libs {
		al := adminLibrary{Library: l}
		if st, ok := s.Watch.State(l.ID); ok && s.St.Config().WatchFolders {
			al.Watch = &st
		}
		others, err := s.St.OtherLibraryFiles(l.ID, l.Paths)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		counts := map[string]int{}
		for _, name := range others {
			counts[name]++
		}
		for _, o := range libs {
			if n := counts[o.Name]; n > 0 {
				al.Elsewhere = append(al.Elsewhere, libraryShare{Library: o.Name, Files: n})
				delete(counts, o.Name)
			}
		}
		out = append(out, al)
	}
	writeJSON(w, out)
}

// libraryViews hides folder paths from non-admins and never returns nil, so
// clients always get a JSON array.
func libraryViews(libs []store.Library, admin bool) []store.Library {
	if libs == nil {
		return []store.Library{}
	}
	if !admin {
		libs = append([]store.Library{}, libs...)
		for i := range libs {
			libs[i].Paths = []string{}
		}
	}
	return libs
}

func fileForUser(f *store.File, admin bool) *store.File {
	if admin {
		return f
	}
	c := *f
	c.Path, c.ProbeError = "", ""
	return &c
}

type homeRow struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Kind      string        `json:"kind"` // landscape | poster
	LibraryID int64         `json:"libraryId,omitempty"`
	Items     []*store.Item `json:"items"`
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	uid := u.ID
	var rows []homeRow
	if cw, err := s.St.ContinueWatching(uid, 20); err == nil && len(cw) > 0 {
		rows = append(rows, homeRow{ID: "continue", Title: "Continue watching", Kind: "landscape", Items: cw})
	}
	if nu, err := s.St.NextUp(uid, 20); err == nil && len(nu) > 0 {
		rows = append(rows, homeRow{ID: "nextup", Title: "Next up", Kind: "landscape", Items: nu})
	}
	const watchlistLimit = 24
	wl, wlErr := s.St.Watchlist(uid, watchlistLimit)
	if wlErr == nil && len(wl) > 0 {
		rows = append(rows, homeRow{ID: "watchlist", Title: "Watchlist", Kind: "poster", Items: wl})
	}
	if fav, err := s.St.Favorites(uid, 24); err == nil && len(fav) > 0 {
		rows = append(rows, homeRow{ID: "favorites", Title: "Favorites", Kind: "poster", Items: fav})
	}
	libs, _ := s.St.Libraries()
	libs = visibleLibraries(libs, u)
	for _, l := range libs {
		items, _, err := s.St.ListItems(uid, store.ListQuery{LibraryID: l.ID, Sort: "latest", Desc: true, Limit: 24, NoTotal: true, Readable: true})
		if err == nil && len(items) > 0 {
			rows = append(rows, homeRow{ID: "lib-" + strconv.FormatInt(l.ID, 10), Title: "Recently added in " + l.Name, Kind: "poster", LibraryID: l.ID, Items: items})
		}
	}
	// A short shelf already contains every visible watchlist ID. If it
	// filled up, check the other rows together for titles beyond the limit.
	if wlErr != nil || len(wl) == watchlistLimit {
		var cards []*store.Item
		for _, row := range rows {
			if row.ID != "watchlist" {
				cards = append(cards, row.Items...)
			}
		}
		s.withWatchlist(uid, cards...)
	} else if len(wl) > 0 {
		listed := make(map[int64]bool, len(wl))
		for _, it := range wl {
			listed[it.ID] = true
		}
		for _, row := range rows {
			for _, it := range row.Items {
				if listed[it.ID] {
					it.UserData.Watchlist = true
				}
			}
		}
	}
	writeJSON(w, map[string]any{"rows": nonNil(rows), "libraries": libraryViews(libs, u.IsAdmin)})
}

func (s *Server) listItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lq := store.ListQuery{
		Kind: q.Get("kind"), Sort: q.Get("sort"), Desc: q.Get("desc") == "1" || q.Get("desc") == "true",
		Genre: q.Get("genre"), Filter: q.Get("filter"), Search: strings.TrimSpace(q.Get("q")),
		Limit: qInt(r, "limit", 100), Offset: qInt(r, "offset", 0),
	}
	lq.LibraryID, _ = strconv.ParseInt(q.Get("library"), 10, 64)
	// An unparsable (e.g. oversized) seed means unseeded, not a fixed order.
	if seed, err := strconv.ParseInt(q.Get("seed"), 10, 64); err == nil {
		lq.Seed = seed
	}
	items, total, err := s.St.ListItems(userOf(r).ID, lq)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.withWatchlist(userOf(r).ID, items...)
	writeJSON(w, map[string]any{"items": nonNil(items), "total": total})
}

// letters counts the titles of a title-sorted /api/items listing by first
// letter (store.LetterCounts), for the library grid's A–Z rail. It takes
// the same library, kind, genre and filter parameters.
func (s *Server) letters(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lq := store.ListQuery{Kind: q.Get("kind"), Genre: q.Get("genre"), Filter: q.Get("filter")}
	lq.LibraryID, _ = strconv.ParseInt(q.Get("library"), 10, 64)
	counts, err := s.St.LetterCounts(userOf(r).ID, lq)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, counts)
}

func (s *Server) genres(w http.ResponseWriter, r *http.Request) {
	lib, _ := strconv.ParseInt(r.URL.Query().Get("library"), 10, 64)
	g, err := s.St.Genres(userOf(r).ID, lib)
	writeList(w, g, err)
}

// searchPerson is a cast or crew match: the name, how many titles list them
// and where their picture is.
type searchPerson struct {
	Name   string       `json:"name"`
	Titles int          `json:"titles"`
	Image  *personImage `json:"image,omitempty"`
}

type searchTotals struct {
	Movies   int `json:"movies"`
	Shows    int `json:"shows"`
	Episodes int `json:"episodes"`
}

type searchResult struct {
	Movies   []*store.Item  `json:"movies"`
	Shows    []*store.Item  `json:"shows"`
	Episodes []*store.Item  `json:"episodes"`
	People   []searchPerson `json:"people"`
	Totals   searchTotals   `json:"totals"`
}

// Each kind sends its first searchCap matches and how many there are;
// ?all=movies (shows, episodes) sends up to searchAllCap of that kind.
const searchCap, searchAllCap, searchPeopleCap = 40, 500, 12

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	all := r.URL.Query().Get("all")
	uid := userOf(r).ID
	out := searchResult{Movies: []*store.Item{}, Shows: []*store.Item{}, Episodes: []*store.Item{}, People: []searchPerson{}}
	if q == "" {
		writeJSON(w, out)
		return
	}
	limit := func(kind string) int {
		if all == kind {
			return searchAllCap
		}
		return searchCap
	}
	lim := map[string]int{"movie": limit("movies"), "show": limit("shows"), "episode": limit("episodes")}
	if res, err := s.St.Search(uid, q, lim); err == nil {
		out.Movies, out.Shows, out.Episodes = nonNil(res.Movies), nonNil(res.Shows), nonNil(res.Episodes)
		out.Totals = searchTotals{Movies: res.Totals["movie"], Shows: res.Totals["show"], Episodes: res.Totals["episode"]}
	} else {
		s.Log.Warnf("search: %v", err)
	}
	s.withWatchlist(uid, append(slices.Clone(out.Movies), out.Shows...)...)
	if people, err := s.St.SearchPeople(uid, q, searchPeopleCap); err == nil {
		for _, p := range people {
			sp := searchPerson{Name: p.Name, Titles: p.Titles}
			if p.ImageItem != 0 {
				sp.Image = &personImage{ItemID: p.ImageItem, UpdatedAt: p.ImageAt, Index: p.ImageIndex}
			}
			out.People = append(out.People, sp)
		}
	}
	writeJSON(w, out)
}

type fileView struct {
	*store.File
	Name      string         `json:"name"`
	Edition   string         `json:"edition,omitempty"` // from the file name: tells versions apart
	Part      int            `json:"part,omitempty"`    // cd1/part 2…: one part of a split film
	Subtitles []store.Stream `json:"subtitles"`
	Cached    bool           `json:"cached"`
	// Unreadable: ffprobe couldn't read the file and it has no media info
	// (damaged or still downloading), so it can't play. Viewers get this
	// flag but not the probe error.
	Unreadable bool `json:"unreadable,omitempty"`
}

func (s *Server) fileViews(itemID int64, admin bool) []fileView {
	files, _ := s.St.ItemFiles(itemID)
	return s.viewsOf(files, admin)
}

func (s *Server) viewsOf(files []*store.File, admin bool) []fileView {
	out := []fileView{}
	for _, f := range files {
		fv := fileView{File: f, Name: filepath.Base(f.Path), Edition: library.Edition(f.Path), Part: library.Part(f.Path),
			Cached: s.Cache.IsCached(f.ID), Unreadable: f.Unreadable()}
		fv.Subtitles = s.subtitleStreams(f)
		fv.File = fileForUser(f, admin)
		out = append(out, fv)
	}
	return out
}

// extraView is a local extra on a title's page.
type extraView struct {
	ID       int64   `json:"id"` // the file id, played with the title's id
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Duration float64 `json:"duration"`
}

// extraLabels name the extra types where a file name gives no title.
var extraLabels = map[string]string{
	library.ExtraTrailer: "Trailer", library.ExtraFeaturette: "Featurette", library.ExtraBehindTheScenes: "Behind the scenes",
	library.ExtraDeleted: "Deleted scene", library.ExtraInterview: "Interview", library.ExtraScene: "Scene",
	library.ExtraShort: "Short", library.ExtraOther: "Extra",
}

// extraName is what an extra is called: its cleaned file name, or its type.
func extraName(f *store.File) string {
	if t := library.ExtraTitle(filepath.Base(f.Path)); t != "" {
		return t
	}
	if l := extraLabels[f.Extra]; l != "" {
		return l
	}
	return "Extra"
}

// extraViews lists a movie's or show's local extras, trailers first.
func (s *Server) extraViews(itemID int64) []extraView {
	files, _ := s.St.ItemExtras(itemID)
	out := []extraView{}
	for _, f := range files {
		out = append(out, extraView{ID: f.ID, Type: f.Extra, Title: extraName(f), Duration: f.Duration})
	}
	rank := func(e extraView) int {
		if e.Type == library.ExtraTrailer {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b extraView) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

func (s *Server) itemDetail(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	u := userOf(r)
	it, err := s.St.ItemForUser(id, u.ID)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	s.withWatchlist(u.ID, it)
	// ?extra=<file id>: what the player needs to play one of the title's
	// local extras, in place of its own files and episodes.
	if x := qInt(r, "extra", 0); x > 0 {
		extras, _ := s.St.ItemExtras(it.ID)
		for _, f := range extras {
			if int(f.ID) == x {
				writeJSON(w, map[string]any{"item": it, "segments": []any{}, "files": s.viewsOf([]*store.File{f}, u.IsAdmin),
					"extra": extraView{ID: f.ID, Type: f.Extra, Title: extraName(f), Duration: f.Duration}})
				return
			}
		}
		writeErr(w, 404, "this extra is no longer in the library")
		return
	}
	out := map[string]any{"item": it, "segments": s.segments(it.ID)}
	if it.Kind == "movie" {
		if c, err := s.St.ItemCollection(it.ID); err == nil {
			out["collection"] = c
		}
	}
	switch it.Kind {
	case "movie", "episode":
		out["files"] = s.fileViews(it.ID, u.IsAdmin)
	case "show", "season":
		ch, _ := s.St.ChildCards(it.ID, u.ID)
		out["children"] = nonNil(ch)
	}
	if it.ShowID > 0 {
		if show, err := s.St.ItemForUser(it.ShowID, u.ID); err == nil {
			out["show"] = show
		}
	}
	if it.Kind == "episode" {
		if season, err := s.St.Item(it.ParentID); err == nil {
			out["season"] = season
		}
		if prev, next, err := s.St.AdjacentEpisodes(it, u.ID); err == nil {
			if prev != nil {
				out["prev"] = prev
			}
			if next != nil {
				out["next"] = next
			}
		}
	}
	if it.Kind == "movie" || it.Kind == "show" {
		if ex := s.extraViews(it.ID); len(ex) > 0 {
			out["extras"] = ex
		}
	}
	if it.Kind == "show" {
		// "Play" on a show resumes the next unwatched episode.
		if next, err := s.St.ShowNextEpisode(it.ID, u.ID); err == nil && next != nil {
			out["nextEpisode"] = next
		}
	}
	writeJSON(w, out)
}

func (s *Server) itemChildren(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	ch, err := s.St.ChildCards(it.ID, userOf(r).ID)
	writeList(w, ch, err)
}

func (s *Server) setPlayed(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	id := it.ID
	var req struct {
		Played bool `json:"played"`
		// Position is for taking back a "Mark watched": the resume point, in
		// seconds, that it cleared. Only for one title, not a show or season.
		Position float64 `json:"position,omitempty"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if req.Position < 0 || (req.Position > 0 && (req.Played || it.Kind == "show" || it.Kind == "season")) {
		writeErr(w, 400, "a position only goes with marking one title unwatched")
		return
	}
	if err := s.St.MarkTreePlayed(userOf(r).ID, id, req.Played, req.Position); err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// clearProgress removes the item from Continue Watching by dropping its
// resume point; a watched title stays watched.
func (s *Server) clearProgress(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	if err := s.St.ClearProgress(userOf(r).ID, it.ID); err != nil {
		writeErr(w, 500, "couldn't clear your progress")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) setFavorite(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	id := it.ID
	var req struct{ Favorite bool }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if err := s.St.SetFavorite(userOf(r).ID, id, req.Favorite); err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// MissingEpisodes is a show's episodes its metadata provider lists that
// aren't in the library: aired ones and ones still to come.
type MissingEpisodes struct {
	// Guide is false until the show has an episode guide from its current
	// match (it's fetched with its metadata).
	Guide    bool                 `json:"guide"`
	Episodes []store.GuideEpisode `json:"episodes"`
}

// missingEpisodes lists a show's missing and upcoming episodes. Air dates
// are left to the client, which knows the viewer's date.
func (s *Server) missingEpisodes(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	if it.Kind != "show" {
		writeErr(w, 400, "only shows have missing episodes")
		return
	}
	out := MissingEpisodes{Episodes: []store.GuideEpisode{}}
	if it.MetaStatus == store.MetaMatched {
		eps, ok, err := s.St.MissingEpisodes(it)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		out.Guide = ok
		if ok {
			out.Episodes = eps
		}
	}
	writeJSON(w, out)
}

// shuffle returns a show's or a season's episodes in random order. A show
// leaves out its specials, unless that's all it has.
func (s *Server) shuffle(w http.ResponseWriter, r *http.Request) {
	it, ok := s.pathItem(w, r)
	if !ok {
		return
	}
	id, uid := it.ID, userOf(r).ID
	var err error
	var eps []*store.Item
	switch it.Kind {
	case "show":
		eps, err = s.St.ShowEpisodes(id, uid)
		if regular := slices.DeleteFunc(slices.Clone(eps), func(e *store.Item) bool { return e.Season == 0 }); len(regular) > 0 {
			eps = regular
		}
	case "season":
		eps, err = s.St.Children(id, uid)
	default:
		writeErr(w, 400, "only shows and seasons can be shuffled")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	rand.Shuffle(len(eps), func(i, j int) { eps[i], eps[j] = eps[j], eps[i] })
	writeJSON(w, nonNil(eps))
}
