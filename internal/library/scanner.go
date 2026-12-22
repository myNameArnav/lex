package library

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/logx"
	"lex/internal/store"
)

type Status struct {
	Running    bool   `json:"running"`
	Phase      string `json:"phase"`
	Library    string `json:"library"`
	Found      int    `json:"found"`
	Added      int    `json:"added"`
	Removed    int    `json:"removed"`
	Changed    int    `json:"changed"`
	ProbeTotal int    `json:"probeTotal"`
	ProbeDone  int    `json:"probeDone"`
	Current    string `json:"current"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt"`
	LastError  string `json:"lastError,omitempty"`
	// touched: the pass changed the library in a way the counts above
	// don't show (an extra added or moved, a file moved to another title,
	// emptied titles pruned).
	touched bool
}

// changed reports whether the pass changed the library or probed files.
func (st Status) changed() bool {
	return st.touched || st.Added+st.Changed+st.Removed+st.ProbeTotal > 0
}

type Scanner struct {
	st      *store.Store
	ffprobe string
	log     *logx.Logger
	// OnDone is invoked after a scan+probe pass completes. changed is false
	// when the pass found nothing new, changed or removed and probed
	// nothing, so work that follows library changes can be skipped.
	OnDone func(changed bool)
	// OnProbed is invoked after each file is probed.
	OnProbed func(f *store.File, info *store.MediaInfo)
	// OnFileChanged is invoked with a file that was removed from the
	// library or whose contents changed (as it was before the change), so
	// copies derived from it (the SSD cache, subtitles, seek previews, the
	// item's thumbnail) can be dropped.
	OnFileChanged func(f *store.File)

	run          sync.Mutex // one scan at a time
	mu           sync.Mutex
	status       Status
	queued       bool
	queuedID     int64
	queuedFolder string
	lastFull     int64
}

func NewScanner(st *store.Store, ffprobe string, log *logx.Logger) *Scanner {
	return &Scanner{st: st, ffprobe: ffprobe, log: log}
}

func (s *Scanner) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Scanner) update(fn func(*Status)) {
	s.mu.Lock()
	fn(&s.status)
	s.mu.Unlock()
}

// Trigger starts a background scan. If one is running, another pass is queued.
func (s *Scanner) Trigger(libID int64) { s.TriggerFolder(libID, "") }

// TriggerFolder coalesces overlapping requests, widening the scope only
// when the requests cover different folders or libraries.
func (s *Scanner) TriggerFolder(libID int64, folder string) {
	s.mu.Lock()
	if s.status.Running {
		if !s.queued {
			s.queuedID, s.queuedFolder = libID, folder
		} else if s.queuedID != libID {
			s.queuedID, s.queuedFolder = 0, ""
		} else if s.queuedFolder != folder {
			s.queuedFolder = ""
		}
		s.queued = true
		s.mu.Unlock()
		return
	}
	s.status.Running = true
	s.mu.Unlock()
	go s.scan(context.Background(), libID, folder)
}

// LastFull excludes folder updates so a busy watcher cannot postpone
// reconciliation of missed events indefinitely.
func (s *Scanner) LastFull() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Unix(s.lastFull, 0)
}

func (s *Scanner) ScanAll(ctx context.Context, libID int64) { s.scan(ctx, libID, "") }

func (s *Scanner) scan(ctx context.Context, libID int64, folder string) {
	s.run.Lock()
	defer s.run.Unlock()
	for {
		s.update(func(st *Status) {
			*st = Status{Running: true, Phase: "scanning", StartedAt: time.Now().Unix()}
		})
		start := time.Now()
		libs, err := s.st.Libraries()
		if err != nil {
			s.log.Errorf("scan: %v", err)
		}
		for _, lib := range libs {
			if libID > 0 && lib.ID != libID {
				continue
			}
			s.update(func(st *Status) { st.Library = lib.Name })
			if err := s.scanFolder(ctx, lib, folder); err != nil {
				s.log.Errorf("scan library %q: %v", lib.Name, err)
				s.update(func(st *Status) { st.LastError = err.Error() })
			}
		}
		st := s.Status()
		s.log.Infof("scan finished in %s: found=%d added=%d changed=%d removed=%d", time.Since(start).Round(time.Millisecond), st.Found, st.Added, st.Changed, st.Removed)
		s.probeAll(ctx)
		s.update(func(st *Status) {
			st.Phase = "idle"
			st.Current = ""
			st.FinishedAt = time.Now().Unix()
			if folder == "" && libID == 0 {
				s.lastFull = st.FinishedAt
			}
		})
		if s.OnDone != nil {
			s.OnDone(s.Status().changed())
		}
		s.mu.Lock()
		again := s.queued
		s.status.Running = again
		s.queued = false
		libID, folder = s.queuedID, s.queuedFolder
		s.mu.Unlock()
		if !again {
			return
		}
	}
}

type entry struct {
	path  string
	root  string
	size  int64
	mtime int64
	// extra is a local extra's type ("" for a title's own video), and
	// owner the folder of the title it belongs to.
	extra string
	owner string
	// stem is a suffix-named extra's name before the suffix, which says
	// which movie it is for when a folder has several.
	stem string
}

// target is the item a file should belong to.
type target struct {
	kind      string // movie | episode
	title     string
	year      int
	hint      store.Hint
	key       string
	showKey   string
	showTitle string
	showYear  int
	showHint  store.Hint
	season    int
	episode   int
	epEnd     int
	airDate   string // date-named episode (YYYY-MM-DD)
}

func (s *Scanner) scanLibrary(ctx context.Context, lib store.Library) error {
	return s.scanFolder(ctx, lib, "")
}

// Keep the original root for classification. Only descend into a direct
// child of a current library root, never a stale watch or a symlink.
func (s *Scanner) scanFolder(ctx context.Context, lib store.Library, folder string) error {
	roots := lib.Paths
	var existing []*store.File
	var err error
	if folder != "" {
		valid := false
		for _, root := range lib.Paths {
			if filepath.Dir(folder) == filepath.Clean(root) && folder != filepath.Clean(root) {
				fi, e := os.Lstat(folder)
				valid = e == nil && fi.IsDir() && filepath.Clean(folder) == folder
				break
			}
		}
		if !valid {
			return s.scanLibrary(ctx, lib)
		}
		roots = []string{folder}
		existing, err = s.st.FolderFiles(lib.ID, folder)
	} else {
		existing, err = s.st.LibraryFiles(lib.ID)
	}
	if err != nil {
		return err
	}
	byPath := make(map[string]*store.File, len(existing))
	for _, f := range existing {
		byPath[f.Path] = f
	}
	var entries, extras []entry
	okRoots := map[string]bool{}
	// Directories and files that couldn't be read this time (permissions, a
	// flaky network share): their existing records are kept, not treated as
	// deleted — removing them would also drop watch progress and favorites.
	var unreadableDirs []string
	unreadable := map[string]bool{}
	for _, start := range roots {
		start = filepath.Clean(start)
		root := start
		if folder != "" {
			root = filepath.Dir(start)
		}
		fi, err := os.Stat(start)
		if err != nil || !fi.IsDir() {
			s.log.Warnf("library %q: path %s unavailable (%v); keeping existing items", lib.Name, start, err)
			continue
		}
		n := 0
		warmed := ""
		walkErr := filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == start {
					return err
				}
				s.log.Warnf("scan: %s: %v", p, err)
				if d == nil || d.IsDir() {
					unreadableDirs = append(unreadableDirs, p)
					if d != nil {
						return fs.SkipDir
					}
					return nil
				}
				unreadable[p] = true
				return nil
			}
			if p == start && !d.IsDir() {
				return fs.ErrInvalid
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			name := d.Name()
			if d.IsDir() {
				if p != root && (SkipDir(name) || strings.EqualFold(name, "bdmv") || strings.EqualFold(name, "video_ts")) {
					return fs.SkipDir
				}
				// An extras folder in the library root belongs to no title.
				if filepath.Dir(p) == root && ExtraDir(name) != "" {
					return fs.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || !IsVideo(name) {
				return nil
			}
			if dir := filepath.Dir(p); dir != warmed {
				warmed = dir
				warmDir(dir)
			}
			e := entry{path: p, root: root}
			if kind, owner := extraFolder(root, p); kind != "" {
				e.extra, e.owner = kind, owner
			} else if kind, stem, ok := ExtraSuffix(name); ok {
				if kind == "" { // a sample
					return nil
				}
				e.extra, e.owner, e.stem = kind, filepath.Dir(p), stem
			}
			info, err := d.Info()
			if err != nil {
				unreadable[p] = true
				return nil
			}
			if IsSample(name, info.Size()) {
				return nil
			}
			e.size, e.mtime = info.Size(), info.ModTime().Unix()
			if e.extra != "" {
				extras = append(extras, e)
				return nil
			}
			entries = append(entries, e)
			n++
			return nil
		})
		if walkErr != nil {
			s.log.Warnf("library %q: walking %s failed: %v", lib.Name, start, walkErr)
			continue
		}
		// An empty root while we still have files there usually means an
		// unmounted share: don't wipe the library.
		if n == 0 {
			had := false
			for p := range byPath {
				if strings.HasPrefix(p, start+string(filepath.Separator)) {
					had = true
					break
				}
			}
			if had {
				s.log.Warnf("library %q: %s is empty; assuming it is unmounted and keeping items", lib.Name, start)
				continue
			}
		}
		okRoots[start] = true
	}
	// Never treat an unexpected disappearance as a deletion on the
	// evidence of a single folder. A missed rename may have moved the
	// file (and its watch history) anywhere in this library.
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		seen[e.path] = true
	}
	if folder != "" && okRoots[folder] {
		for _, f := range existing {
			if f.Extra == "" && !seen[f.Path] && !unreadable[f.Path] && !underAny(f.Path, unreadableDirs) {
				return s.scanLibrary(ctx, lib)
			}
		}
	}
	s.update(func(st *Status) { st.Found += len(entries) })
	// A file can only be in one library: files another library (nested in
	// this one's folders, or enclosing them) already has stay there.
	others, err := s.st.OtherLibraryFiles(lib.ID, roots)
	if err != nil {
		return err
	}
	elsewhere := 0

	// Decide per directory between folder- and file-named movies.
	oneMovie := movieFolders(entries)
	hints := &hintCache{m: map[string]store.Hint{}}
	cache := map[string]int64{}
	// Files that vanished, keyed by size+mtime: a new file with the same key
	// is the same file moved or renamed (e.g. by Sonarr/Radarr).
	type fkey struct{ size, mtime int64 }
	vanished := map[fkey][]*store.File{}
	for p, f := range byPath {
		// Extras aren't followed when moved: they hold no watch state.
		if f.Extra == "" && !seen[p] && !unreadable[p] && !underAny(p, unreadableDirs) {
			k := fkey{f.Size, f.Mtime}
			vanished[k] = append(vanished[k], f)
		}
	}
	owners := &extraOwners{dirs: map[string][]int64{}, keys: map[string]int64{}}
	for _, e := range entries {
		if _, ok := others[e.path]; ok && byPath[e.path] == nil {
			elsewhere++
			continue
		}
		t := classify(lib, e, oneMovie, hints)
		itemID, err := s.ensureItem(lib, t, cache)
		if err != nil {
			s.log.Errorf("scan: %s: %v", e.path, err)
			continue
		}
		owners.add(e, t, itemID, cache)
		if f := byPath[e.path]; f != nil {
			if f.Size != e.size || f.Mtime != e.mtime {
				s.st.MarkFileChanged(f.ID, e.size, e.mtime)
				s.fileChanged(f)
				s.update(func(st *Status) { st.Changed++ })
			}
			if f.ItemID != itemID {
				if err := s.st.MoveFile(f.ID, f.ItemID, itemID); err != nil {
					s.log.Errorf("scan: move %s to another item: %v", e.path, err)
				}
				s.update(func(st *Status) { st.touched = true })
			}
			continue
		}
		if cands := vanished[fkey{e.size, e.mtime}]; len(cands) > 0 && e.size > 0 {
			old := cands[0]
			vanished[fkey{e.size, e.mtime}] = cands[1:]
			if err := s.st.RelocateFile(old.ID, e.path, old.ItemID, itemID); err == nil {
				s.log.Infof("scan: %s moved to %s", filepath.Base(old.Path), e.path)
				delete(byPath, old.Path)
				s.update(func(st *Status) { st.Changed++ })
				continue
			}
		}
		if _, err := s.st.InsertFile(&store.File{ItemID: itemID, LibraryID: lib.ID, Path: e.path, Size: e.size, Mtime: e.mtime}); err != nil {
			// Same path may exist in another library; skip.
			s.log.Warnf("scan: add %s: %v", e.path, err)
			continue
		}
		s.update(func(st *Status) { st.Added++ })
	}
	for _, e := range extras {
		if _, ok := others[e.path]; ok && byPath[e.path] == nil {
			continue
		}
		itemID := owners.of(e)
		if itemID == 0 {
			continue // no title to attach it to: removed below if indexed
		}
		seen[e.path] = true
		if f := byPath[e.path]; f != nil {
			if f.Size != e.size || f.Mtime != e.mtime {
				s.st.MarkFileChanged(f.ID, e.size, e.mtime)
				s.fileChanged(f)
				s.update(func(st *Status) { st.touched = true })
			}
			if f.ItemID != itemID || f.Extra != e.extra {
				if err := s.st.SetExtra(f.ID, itemID, e.extra); err != nil {
					s.log.Errorf("scan: extra %s: %v", e.path, err)
				}
				s.update(func(st *Status) { st.touched = true })
			}
			continue
		}
		if _, err := s.st.InsertFile(&store.File{ItemID: itemID, LibraryID: lib.ID, Path: e.path, Size: e.size, Mtime: e.mtime, Extra: e.extra}); err != nil {
			s.log.Warnf("scan: add extra %s: %v", e.path, err)
			continue
		}
		s.update(func(st *Status) { st.touched = true })
	}
	if elsewhere > 0 {
		s.log.Infof("library %q: %d file(s) skipped: already in another library", lib.Name, elsewhere)
	}
	removed := 0
	for p, f := range byPath {
		if seen[p] || unreadable[p] || underAny(p, unreadableDirs) {
			continue
		}
		inOkRoot := false
		for r := range okRoots {
			if strings.HasPrefix(p, r+string(filepath.Separator)) || p == r {
				inOkRoot = true
				break
			}
		}
		// Files outside any configured path (path removed from library) go too.
		inAnyRoot := false
		for _, r := range lib.Paths {
			if strings.HasPrefix(p, filepath.Clean(r)+string(filepath.Separator)) {
				inAnyRoot = true
			}
		}
		if inOkRoot || !inAnyRoot {
			if err := s.st.DeleteFile(f.ID); err != nil {
				s.log.Errorf("scan: remove %s: %v", p, err)
				continue
			}
			s.fileChanged(f)
			removed++
		}
	}
	s.update(func(st *Status) { st.Removed += removed })
	if folder != "" && removed == 0 && !s.Status().touched {
		return nil
	}
	if n, err := s.st.PruneEmpty(lib.ID); err != nil {
		return err
	} else if n > 0 {
		s.update(func(st *Status) { st.touched = true })
	}
	if folder != "" {
		return nil
	}
	return s.st.SetLibraryScanned(lib.ID)
}

// extraFolder returns the extra type and owner folder of a video inside an
// extras folder ("Movie (2020)/Featurettes/Making of.mkv" is a featurette of
// the title in "Movie (2020)"); "" when p isn't in one (or only in one in
// the library root, which the scan skips).
func extraFolder(root, p string) (kind, owner string) {
	rel, err := filepath.Rel(root, filepath.Dir(p))
	if err != nil || rel == "." {
		return "", ""
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for i, d := range parts {
		if k := ExtraDir(d); k != "" {
			if i == 0 {
				return "", ""
			}
			return k, filepath.Join(append([]string{root}, parts[:i]...)...)
		}
	}
	return "", ""
}

// extraOwners finds the title an extra belongs to: the show whose episodes
// are in (or under) its folder, else the one movie in it. A folder with
// several movies only gets suffix-named extras ("Movie (2020)-trailer.mkv"),
// matched to their movie by name.
type extraOwners struct {
	dirs  map[string][]int64 // folder -> movies in it, or its show
	shows map[string]int64
	keys  map[string]int64 // movie key -> id
}

func (o *extraOwners) add(e entry, t target, itemID int64, cache map[string]int64) {
	dir := filepath.Dir(e.path)
	if t.kind == "movie" {
		o.keys[t.key] = itemID
		for _, id := range o.dirs[dir] {
			if id == itemID {
				return
			}
		}
		o.dirs[dir] = append(o.dirs[dir], itemID)
		return
	}
	showID := cache["show\x00"+t.showKey]
	if showID == 0 {
		return
	}
	if o.shows == nil {
		o.shows = map[string]int64{}
	}
	// The episode's folder and every folder up to the show's.
	for d := dir; ; d = filepath.Dir(d) {
		o.shows[d] = showID
		if d == t.showKey || d == e.root || len(d) <= len(e.root) {
			break
		}
	}
}

func (o *extraOwners) of(e entry) int64 {
	if id := o.shows[e.owner]; id > 0 {
		return id
	}
	movies := o.dirs[e.owner]
	if len(movies) == 1 {
		return movies[0]
	}
	if e.stem != "" && len(movies) > 1 {
		title, year := CleanTitle(e.stem)
		return o.keys[e.owner+"#"+Normalize(title)+strconv.Itoa(year)]
	}
	return 0
}

func (s *Scanner) fileChanged(f *store.File) {
	if s.OnFileChanged != nil {
		s.OnFileChanged(f)
	}
}

// underAny reports whether path is one of dirs or inside one of them.
func underAny(path string, dirs []string) bool {
	for _, d := range dirs {
		if path == d || strings.HasPrefix(path, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (s *Scanner) ensureItem(lib store.Library, t target, cache map[string]int64) (int64, error) {
	get := func(kind, key string, mk func() *store.Item, refresh func(*store.Item)) (int64, error) {
		ck := kind + "\x00" + key
		if id, ok := cache[ck]; ok {
			return id, nil
		}
		it, err := s.st.FindItemByPath(lib.ID, kind, key)
		if err == nil {
			if refresh != nil {
				refresh(it)
			}
			cache[ck] = it.ID
			return it.ID, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
		n := mk()
		n.LibraryID = lib.ID
		n.Kind = kind
		n.Path = key
		id, err := s.st.InsertItem(n)
		if err != nil {
			return 0, err
		}
		cache[ck] = id
		return id, nil
	}
	if t.kind == "movie" {
		return get("movie", t.key, func() *store.Item {
			return &store.Item{Title: t.title, Year: t.year, Hint: t.hint}
		}, func(it *store.Item) {
			if it.Hint != t.hint && !it.MetaLocked {
				s.st.SetItemStructure(it.ID, t.title, t.year, 0, 0, 0, t.hint)
				if it.MetaStatus == store.MetaNotFound {
					s.st.SetMetaStatus(it.ID, store.MetaPending)
				}
			}
		})
	}
	showID, err := get("show", t.showKey, func() *store.Item {
		return &store.Item{Title: t.showTitle, Year: t.showYear, Hint: t.showHint}
	}, func(it *store.Item) {
		if it.Hint != t.showHint && !it.MetaLocked {
			s.st.SetItemStructure(it.ID, t.showTitle, t.showYear, 0, 0, 0, t.showHint)
			if it.MetaStatus == store.MetaNotFound {
				s.st.SetMetaStatus(it.ID, store.MetaPending)
			}
		}
	})
	if err != nil {
		return 0, err
	}
	if t.airDate != "" {
		// The metadata agent moves date-named episodes out of their year
		// into the provider's season; once that happened the episode is
		// found by its key, and its year season isn't made again.
		ck := "episode\x00" + t.key
		if id, ok := cache[ck]; ok {
			return id, nil
		}
		if it, err := s.st.FindItemByPath(lib.ID, "episode", t.key); err == nil {
			cache[ck] = it.ID
			return it.ID, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return 0, err
		}
	}
	seasonKey := store.SeasonKey(t.showKey, t.season)
	seasonID, err := get("season", seasonKey, func() *store.Item {
		title := fmt.Sprintf("Season %d", t.season)
		if t.season == 0 {
			title = "Specials"
		}
		return &store.Item{Title: title, ParentID: showID, ShowID: showID, Season: t.season}
	}, nil)
	if err != nil {
		return 0, err
	}
	return get("episode", t.key, func() *store.Item {
		return &store.Item{Title: t.title, ParentID: seasonID, ShowID: showID, Season: t.season, Episode: t.episode, EpisodeEnd: t.epEnd, Premiere: t.airDate}
	}, nil)
}

var reEpMarker = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:s\d{1,3}[ ._-]*e\d{1,4}(?:[ ._-]*-?[ ._-]*e\d{1,4})*(?:-\d{1,4})?|\d{1,2}x\d{2,3})`)

func classify(lib store.Library, e entry, oneMovie map[string]*movieDir, hints *hintCache) target {
	rel, _ := filepath.Rel(e.root, e.path)
	parts := strings.Split(filepath.ToSlash(rel), "/")
	dirs := parts[:len(parts)-1]
	base := parts[len(parts)-1]
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	dirSeason := -1
	for i := len(dirs) - 1; i >= 1; i-- { // dirs[0] is the show folder itself
		if s := SeasonFromDir(dirs[i]); s >= 0 {
			dirSeason = s
			break
		}
	}
	isEpisode := false
	switch lib.Kind {
	case "shows":
		isEpisode = true
	case "mixed":
		if dirSeason >= 0 {
			isEpisode = true
		} else if ei, ok := ParseEpisode(base, -1, false); ok && (ei.AirDate != "" || reEpMarker.MatchString(stem)) {
			isEpisode = true
		}
	}
	if !isEpisode {
		return classifyMovie(e, dirs, stem, oneMovie, hints)
	}

	t := target{kind: "episode"}
	ei, ok := ParseEpisode(base, dirSeason, true)
	if len(dirs) > 0 {
		showDir := filepath.Join(e.root, dirs[0])
		t.showKey = showDir
		t.showTitle, t.showYear = CleanTitle(dirs[0])
		t.showHint = hints.get(showDir, "show")
	} else {
		// Loose episode file in the library root: derive the show from the name.
		name := stem
		if loc := reEpMarker.FindStringIndex(stem); loc != nil && loc[0] > 0 {
			name = stem[:loc[0]]
		} else if _, start, _, ok := airDate(stem); ok && ei.AirDate != "" && start > 0 {
			name = stem[:start]
		}
		t.showTitle, t.showYear = CleanTitle(name)
		t.showKey = e.root + "#" + Normalize(t.showTitle)
	}
	if t.showHint.Title != "" {
		t.showTitle = t.showHint.Title
	}
	if t.showHint.Year > 0 {
		t.showYear = t.showHint.Year
	}
	t.showHint.Title, t.showHint.Year = t.showTitle, t.showYear

	switch {
	case ok && ei.AirDate != "":
		t.season, t.episode, t.airDate = ei.Season, ei.Episode, ei.AirDate
		t.key = t.showKey + "|D" + ei.AirDate
		t.title = datedEpisodeTitle(stem)
		if t.title == "" {
			t.title = ei.AirDate
		}
	case ok:
		t.season, t.episode, t.epEnd = ei.Season, ei.Episode, ei.EpisodeEnd
		if dirSeason >= 0 && !ei.HasSeason {
			t.season = dirSeason
		}
		t.key = fmt.Sprintf("%s|S%dE%d", t.showKey, t.season, t.episode)
		t.title = episodeTitle(stem)
		if t.title == "" {
			t.title = fmt.Sprintf("Episode %d", t.episode)
		}
	default:
		t.season = max(dirSeason, 0)
		t.key = e.path
		t.title, _ = CleanTitle(stem)
	}
	return t
}

// episodeTitle pulls "Pilot" out of "Show - S01E01 - Pilot HDTV-1080p".
func episodeTitle(stem string) string {
	loc := reEpMarker.FindStringIndex(stem)
	if loc == nil {
		return ""
	}
	return titleAfter(stem[loc[1]:])
}

// datedEpisodeTitle pulls "Guest Name" out of
// "The.Daily.Show.2024.03.05.Guest.Name.1080p.WEB".
func datedEpisodeTitle(stem string) string {
	_, _, end, ok := airDate(stem)
	if !ok {
		return ""
	}
	return titleAfter(stem[end:])
}

// titleAfter cleans the part of a name after its episode marker.
func titleAfter(rest string) string {
	rest = strings.TrimLeft(rest, " -._")
	if rest == "" {
		return ""
	}
	norm := normalizeSeparators(rest)
	if l := reJunk.FindStringIndex(norm); l != nil {
		norm = norm[:l[0]]
	}
	norm = reBrackets.ReplaceAllString(norm, " ")
	norm = strings.Trim(reSpaces.ReplaceAllString(norm, " "), " -_.")
	return norm
}

func classifyMovie(e entry, dirs []string, stem string, oneMovie map[string]*movieDir, hints *hintCache) target {
	t := target{kind: "movie"}
	dir := filepath.Dir(e.path)
	fileTitle, fileYear := CleanTitle(stem)
	if md := oneMovie[dir]; len(dirs) > 0 && md != nil {
		dirName := dirs[len(dirs)-1]
		dt, dy := CleanTitle(dirName)
		t.title, t.year = dt, dy
		if dy == 0 && md.year > 0 {
			t.title, t.year = md.title, md.year
		}
		t.key = dir
		t.hint = hints.get(dir, "movie")
	} else {
		t.title, t.year = fileTitle, fileYear
		t.key = dir + "#" + Normalize(fileTitle) + strconv.Itoa(fileYear)
		t.hint = hints.getFile(e.path)
	}
	if t.hint.Title != "" {
		t.title = t.hint.Title
	}
	if t.hint.Year > 0 {
		t.year = t.hint.Year
	}
	t.hint.Title, t.hint.Year = t.title, t.year
	return t
}

// movieDir describes a folder whose videos are all one movie. title and year
// come from the file names, for folders whose own name has no year.
type movieDir struct {
	title string
	year  int
}

// movieFolders finds the directories whose videos are one movie: a single
// file, or versions of the same film (Movie.1080p.mkv next to
// Movie.2160p.mkv). Those are keyed by the folder, so adding or removing a
// version never changes the movie's item (and with it watch progress,
// favorites and a manual match); folders holding different films are keyed
// per file.
func movieFolders(entries []entry) map[string]*movieDir {
	type parsed struct {
		raw   string
		title string
		year  int
	}
	byDir := map[string][]parsed{}
	for _, e := range entries {
		base := filepath.Base(e.path)
		t, y := CleanTitle(strings.TrimSuffix(base, filepath.Ext(base)))
		dir := filepath.Dir(e.path)
		byDir[dir] = append(byDir[dir], parsed{t, Normalize(t), y})
	}
	out := make(map[string]*movieDir, len(byDir))
	for dir, files := range byDir {
		// Versions parse to the same title (quality, edition and release
		// tags are dropped) and, where they carry one, the same year as
		// each other and the folder.
		_, year := CleanTitle(filepath.Base(dir))
		same := true
		md := &movieDir{}
		for _, f := range files {
			same = same && f.title == files[0].title
			if f.year == 0 {
				continue
			}
			if year == 0 {
				year = f.year
			} else if f.year != year {
				same = false
			}
			// The same name whichever versions are present.
			if md.year == 0 || f.raw < md.title {
				md.title, md.year = f.raw, f.year
			}
		}
		if len(files) == 1 || same {
			out[dir] = md
		}
	}
	return out
}

// ---- sidecar hints (.plexmatch, NFO) ----

type hintCache struct{ m map[string]store.Hint }

func (h *hintCache) get(dir, kind string) store.Hint {
	if v, ok := h.m[dir]; ok {
		return v
	}
	var hint store.Hint
	readPlexMatch(filepath.Join(dir, ".plexmatch"), &hint)
	nfo := "movie.nfo"
	if kind == "show" {
		nfo = "tvshow.nfo"
	}
	readNFO(filepath.Join(dir, nfo), &hint)
	h.m[dir] = hint
	return hint
}

func (h *hintCache) getFile(p string) store.Hint {
	var hint store.Hint
	readNFO(strings.TrimSuffix(p, filepath.Ext(p))+".nfo", &hint)
	return hint
}

func readPlexMatch(p string, h *store.Hint) {
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "title":
			h.Title = v
		case "year":
			h.Year, _ = strconv.Atoi(v)
		case "tmdbid":
			h.TMDB = v
		case "tvdbid":
			h.TVDB = v
		case "imdbid":
			h.IMDB = v
		case "guid":
			// e.g. tmdb://12345, tvdb://1234, imdb://tt123
			if a, b, ok := strings.Cut(v, "://"); ok {
				switch a {
				case "tmdb":
					h.TMDB = b
				case "tvdb":
					h.TVDB = b
				case "imdb":
					h.IMDB = b
				}
			}
		}
	}
}

type nfoDoc struct {
	Title     string `xml:"title"`
	Year      int    `xml:"year"`
	TMDBID    string `xml:"tmdbid"`
	IMDBID    string `xml:"imdbid"`
	TVDBID    string `xml:"tvdbid"`
	ID        string `xml:"id"`
	UniqueIDs []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"uniqueid"`
}

func readNFO(p string, h *store.Hint) {
	b, err := os.ReadFile(p)
	if err != nil || len(b) > 1<<20 {
		return
	}
	var d nfoDoc
	if xml.Unmarshal(b, &d) != nil {
		// NFOs are sometimes just a URL; pull ids out of it.
		s := string(b)
		if m := regexp.MustCompile(`tt\d{6,10}`).FindString(s); m != "" && h.IMDB == "" {
			h.IMDB = m
		}
		if m := regexp.MustCompile(`themoviedb\.org/(?:movie|tv)/(\d+)`).FindStringSubmatch(s); m != nil && h.TMDB == "" {
			h.TMDB = m[1]
		}
		return
	}
	if d.Title != "" && h.Title == "" {
		h.Title = strings.TrimSpace(d.Title)
	}
	if d.Year > 0 && h.Year == 0 {
		h.Year = d.Year
	}
	set := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" && *dst == "" {
			*dst = v
		}
	}
	set(&h.TMDB, d.TMDBID)
	set(&h.IMDB, d.IMDBID)
	set(&h.TVDB, d.TVDBID)
	for _, u := range d.UniqueIDs {
		switch strings.ToLower(u.Type) {
		case "tmdb":
			set(&h.TMDB, u.Value)
		case "imdb":
			set(&h.IMDB, u.Value)
		case "tvdb":
			set(&h.TVDB, u.Value)
		}
	}
	if strings.HasPrefix(d.ID, "tt") {
		set(&h.IMDB, d.ID)
	}
}

// ---- probing ----

func (s *Scanner) probeAll(ctx context.Context) {
	total, err := s.st.ProbeCount()
	if err != nil {
		s.log.Errorf("probe: %v", err)
		return
	}
	if total == 0 {
		return
	}
	workers := s.st.Config().ProbeWorkers
	s.update(func(st *Status) { st.Phase = "probing"; st.ProbeTotal = total; st.ProbeDone = 0 })
	s.log.Infof("probing %d files with %d worker(s)", total, workers)
	ch := make(chan *store.File)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range ch {
				s.update(func(st *Status) { st.Current = filepath.Base(f.Path) })
				info, err := s.ProbeFile(ctx, f.Path)
				if err != nil {
					// Failures are retried later with a growing delay (see
					// ProbePage); shutting down isn't the file's fault.
					if ctx.Err() == nil {
						s.log.Warnf("probe %s: %v", f.Path, err)
						s.st.SaveProbe(f.ID, nil, err.Error())
					}
				} else {
					s.st.SaveProbe(f.ID, info, "")
					if s.OnProbed != nil {
						s.OnProbed(f, info)
					}
				}
				s.update(func(st *Status) { st.ProbeDone++ })
			}
		}()
	}
	const batch = 128
	var before int64
pages:
	for ctx.Err() == nil {
		files, err := s.st.ProbePage(before, batch)
		if err != nil {
			s.log.Errorf("probe: %v", err)
			break
		}
		for _, f := range files {
			select {
			case <-ctx.Done():
				break pages
			case ch <- f:
			}
		}
		if len(files) < batch {
			break
		}
		before = files[len(files)-1].ID
	}
	close(ch)
	wg.Wait()
}

// ProbeFile runs ffprobe at reduced priority.
func (s *Scanner) ProbeFile(ctx context.Context, path string) (*store.MediaInfo, error) {
	return Probe(ctx, s.ffprobe, path)
}
