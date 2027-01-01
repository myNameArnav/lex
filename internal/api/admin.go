package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"lex/internal/pathaccess"
	"lex/internal/quiet"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/sysstats"
)

// getConfig sends the settings, without Live TV's lineup, channels,
// streams and playlists: Settings › Live TV reads those from /api/admin/tv,
// putConfig ignores them, and with a big IPTV playlist they were most of
// the response (167 KB, 156 KB of it streams).
func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, configView(s.St.Config()))
}

func configView(c store.Config) store.Config {
	c.TVChannels, c.TVOrder, c.TVHidden, c.TVStreams, c.TVSources, c.TVAutomatic = nil, nil, nil, nil, nil, nil
	return c
}

// putConfig saves the settings sent; the rest stay. Live TV's are left
// alone: Settings › Live TV saves them through /api/admin/tv, and a page
// holding an older copy of the config mustn't put them back.
func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := readJSON(r, &raw); err != nil {
		writeErr(w, 400, "bad config: "+err.Error())
		return
	}
	var old store.Config
	c, err := s.St.UpdateConfig(func(c *store.Config) error {
		old = *c
		if err := json.Unmarshal(raw, c); err != nil {
			return userErr("bad config: " + err.Error())
		}
		c.LiveTV, c.TVChannels, c.TVOrder, c.TVHidden, c.TVStreams, c.TVSources, c.TVAutomatic = old.LiveTV, old.TVChannels, old.TVOrder, old.TVHidden, old.TVStreams, old.TVSources, old.TVAutomatic
		if msg := checkBackupDir(c.BackupDir, old.BackupDir); msg != "" {
			return userErr(msg)
		}
		if msg := checkQuiet(c); msg != "" {
			return userErr(msg)
		}
		addresses, err := store.ServerAddresses(c.Addresses)
		if err != nil {
			return userErr(err.Error())
		}
		c.Addresses = strings.Join(addresses, ", ")
		return nil
	})
	if err != nil {
		writeUserErr(w, err)
		return
	}
	s.Log.Infof("settings updated by %s", userOf(r).Name)
	if old.CacheEnabled && !c.CacheEnabled {
		s.Cache.OnDisable()
	}
	if c.CacheDir != old.CacheDir {
		s.Cache.Reconcile()
	}
	if c.IntroDetect && !old.IntroDetect || c.CreditsDetect && !old.CreditsDetect {
		s.Intro.Trigger()
	}
	if c.Quiet() != old.Quiet() {
		s.Trick.ScheduleChanged()
	} else if c.TrickplayEnabled && !old.TrickplayEnabled {
		s.Trick.Trigger()
	}
	// New metadata credentials: retry everything that failed.
	if c.TMDBKey != old.TMDBKey || c.EnableTMDB != old.EnableTMDB || c.MetadataLanguage != old.MetadataLanguage ||
		c.RadarrURL != old.RadarrURL || c.RadarrKey != old.RadarrKey || c.EnableTVmaze != old.EnableTVmaze {
		s.St.RequeueMetadata("", false, c.TMDBKey != "" && old.TMDBKey == "")
		s.Agent.Trigger()
	}
	writeJSON(w, configView(c))
}

// checkQuiet says what's wrong with the quiet-hours settings, if anything.
func checkQuiet(c *store.Config) string {
	if _, ok := quiet.ParseClock(c.QuietStart); !ok {
		return "quiet hours: start must be a time like 01:00"
	}
	if _, ok := quiet.ParseClock(c.QuietEnd); !ok {
		return "quiet hours: end must be a time like 07:00"
	}
	if !quiet.ValidZone(strings.TrimSpace(c.QuietTimezone)) {
		return "quiet hours: unknown time zone " + strconv.Quote(c.QuietTimezone)
	}
	return ""
}

// cacheSizes are the cache folders' sizes. Walking them (about 4,000
// files) took 666 ms on a Pi each time Settings opened, so they're kept for
// sizesMaxAge and refreshed in the background.
type cacheSizes struct {
	images, subs, trickplay int64
	at                      time.Time // zero: not measured (or just cleared)
}

const sizesMaxAge = time.Minute

func (s *Server) measureSizes() cacheSizes {
	return cacheSizes{sysstats.DirSize(s.Images.Dir), sysstats.DirSize(s.subsDir()), trickplaySize(s), time.Now()}
}

// cachedSizes returns the folder sizes: measured now if there are none,
// else the last ones, starting a refresh when they're over sizesMaxAge.
func (s *Server) cachedSizes() cacheSizes {
	s.sizesMu.Lock()
	cur := s.sizes
	if cur.at.IsZero() {
		s.sizesMu.Unlock()
		cur = s.measureSizes()
		s.sizesMu.Lock()
		s.sizes = cur
		s.sizesMu.Unlock()
		return cur
	}
	if time.Since(cur.at) > sizesMaxAge && !s.sizesBusy {
		s.sizesBusy = true
		go func() {
			fresh := s.measureSizes()
			s.sizesMu.Lock()
			// A clear meanwhile reset sizes: keep it reset (the next
			// request measures again).
			if !s.sizes.at.IsZero() {
				s.sizes = fresh
			}
			s.sizesBusy = false
			s.sizesMu.Unlock()
		}()
	}
	s.sizesMu.Unlock()
	return cur
}

// forgetSizes makes the next adminInfo measure again (a cache was cleared).
func (s *Server) forgetSizes() {
	s.sizesMu.Lock()
	s.sizes = cacheSizes{}
	s.sizesMu.Unlock()
}

func (s *Server) adminInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.St.Config()
	sizes := s.cachedSizes()
	writeJSON(w, map[string]any{
		"version":    s.Version,
		"go":         runtime.Version(),
		"dataDir":    s.DataDir,
		"ffmpeg":     s.FF,
		"hwFallback": stream.LastHWFallback(),
		"imageCache": sizes.images,
		"subsCache":  sizes.subs,
		"trickplay":  sizes.trickplay,
		"dbSize":     fileSize(filepath.Join(s.DataDir, "lex.db")) + fileSize(filepath.Join(s.DataDir, "lex.db-wal")),
		"webhookUrl": "/api/webhook/scan?token=" + cfg.WebhookToken,
		// Containers (e.g. Radarr under Docker/Podman) often can't reach the
		// address the admin's browser uses, such as a Tailscale serve name
		// that only listens on tailscale0, so also offer direct LAN URLs.
		"webhookLanUrls": lanBases(s.ListenAddr, interfaceAddrs()),
	})
}

func interfaceAddrs() []string {
	addrs, _ := net.InterfaceAddrs()
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out
}

// lanBases returns "http://ip:port" for each private IPv4 address the server
// listens on, given the listen address and the host's interface addresses
// (CIDR strings). A loopback-only listener is unreachable from elsewhere, so
// it gets none.
func lanBases(listen string, ifaceAddrs []string) []string {
	out := []string{}
	host, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" {
		return out
	}
	if host != "" {
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLoopback() {
			return out
		}
		if !ip.IsUnspecified() {
			if ip4 := ip.To4(); ip4 != nil && ip4.IsPrivate() {
				out = append(out, "http://"+net.JoinHostPort(ip4.String(), port))
			}
			return out
		}
	}
	for _, a := range ifaceAddrs {
		ip, _, err := net.ParseCIDR(a)
		if err != nil {
			continue
		}
		if ip4 := ip.To4(); ip4 != nil && ip4.IsPrivate() {
			out = append(out, "http://"+net.JoinHostPort(ip4.String(), port))
		}
	}
	return out
}

func trickplaySize(s *Server) int64 {
	if s.Trick == nil {
		return 0
	}
	return sysstats.DirSize(s.Trick.Dir())
}

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

type libReq struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`
	Paths []string `json:"paths"`
}

func cleanPaths(in []string) ([]string, error) {
	var out []string
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			return nil, userErr("enter the folder's full path, not " + p)
		}
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			return nil, userErr("Lex can't open this folder: " + p)
		}
		out = append(out, filepath.Clean(p))
	}
	return out, nil
}

// pathWithin reports whether p is base or a folder inside it.
func pathWithin(p, base string) bool {
	return p == base || base == "/" || strings.HasPrefix(p, base+"/")
}

// checkLibraryPaths rejects a folder listed twice, a folder and one of its
// sub-folders in the same library, and a folder already used by another
// library (nesting across libraries is allowed). self is the library being
// edited (0 when creating). Paths must already be cleaned.
func checkLibraryPaths(paths []string, libs []store.Library, self int64) error {
	if len(paths) == 0 {
		return userErr("add at least one folder")
	}
	for i, p := range paths {
		for _, q := range paths[i+1:] {
			switch {
			case p == q:
				return userErr(fmt.Sprintf("%q is listed twice", p))
			case pathWithin(q, p):
				return userErr(fmt.Sprintf("%q is inside %q; add only one of them", q, p))
			case pathWithin(p, q):
				return userErr(fmt.Sprintf("%q is inside %q; add only one of them", p, q))
			}
		}
	}
	for _, l := range libs {
		if l.ID == self {
			continue
		}
		for _, q := range l.Paths {
			if slices.Contains(paths, filepath.Clean(q)) {
				return userErr(fmt.Sprintf("%q is already in library %q", filepath.Clean(q), l.Name))
			}
		}
	}
	return nil
}

// validLibrary checks a create or update request, naming the field at fault.
func (s *Server) validLibrary(req *libReq, self int64) ([]string, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return nil, userErr("enter a name")
	}
	if req.Kind != "movies" && req.Kind != "shows" && req.Kind != "mixed" {
		return nil, userErr("type must be movies, shows or mixed")
	}
	paths, err := cleanPaths(req.Paths)
	if err != nil {
		return nil, err
	}
	libs, err := s.St.Libraries()
	if err != nil {
		return nil, err
	}
	for _, l := range libs {
		if l.ID != self && strings.EqualFold(l.Name, req.Name) {
			return nil, userErr(fmt.Sprintf("there is already a library called %q", l.Name))
		}
	}
	return paths, checkLibraryPaths(paths, libs, self)
}

// overlapsOther reports whether a folder in paths contains, or is inside,
// a folder of another library. Files there belong to whichever library
// scanned them first, so removing or moving one hands them to the other.
func overlapsOther(paths []string, libs []store.Library, self int64) bool {
	for _, l := range libs {
		if l.ID == self {
			continue
		}
		for _, q := range l.Paths {
			q = filepath.Clean(q)
			for _, p := range paths {
				if p = filepath.Clean(p); pathWithin(p, q) || pathWithin(q, p) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req libReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	paths, err := s.validLibrary(&req, 0)
	if err != nil {
		writeUserErr(w, err)
		return
	}
	lib, err := s.St.CreateLibrary(req.Name, req.Kind, paths)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.Log.Infof("library %q created (%s): %v", lib.Name, lib.Kind, lib.Paths)
	s.Scanner.Trigger(lib.ID)
	writeJSON(w, lib)
}

func (s *Server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req libReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	old, err := s.St.Library(id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	paths, err := s.validLibrary(&req, id)
	if err != nil {
		writeUserErr(w, err)
		return
	}
	if err := s.St.UpdateLibrary(id, req.Name, req.Kind, paths); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Changing the library type changes how every file is classified.
	if old.Kind != req.Kind {
		s.St.DeleteLibraryItems(id)
	}
	// Folders that overlap another library's: rescan both, so files this
	// one let go of (or now covers) end up in the right one.
	if libs, err := s.St.Libraries(); err == nil && overlapsOther(slices.Concat(paths, old.Paths), libs, id) {
		s.Scanner.Trigger(0)
	} else {
		s.Scanner.Trigger(id)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	old, err := s.St.Library(id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	if err := s.St.DeleteLibrary(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// A library nested in (or around) this one gets the files it held.
	if libs, err := s.St.Libraries(); err == nil && overlapsOther(old.Paths, libs, id) {
		s.Scanner.Trigger(0)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryID int64 `json:"libraryId"`
	}
	readJSON(r, &req)
	s.Scanner.Trigger(req.LibraryID)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) tasks(w http.ResponseWriter, r *http.Request) {
	remux, tx := s.Sess.ActiveJobs()
	writeJSON(w, map[string]any{"scan": s.Scanner.Status(), "metadata": s.Agent.Status(), "intro": s.Intro.Status(), "cache": s.Cache.Status(), "trickplay": s.Trick.Status(), "quiet": s.Quiet.Status(), "overloaded": s.Quiet.Constrained(""), "metadataHeld": s.Quiet.Constrained(s.DataDir), "remuxJobs": remux, "transcodeJobs": tx})
}

func (s *Server) refreshAllMetadata(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Missing bool `json:"missingOnly"`
	}
	readJSON(r, &req)
	s.St.RequeueMetadata("", !req.Missing, false)
	s.Agent.Trigger()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) metaSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	if kind != "show" {
		kind = "movie"
	}
	year, _ := strconv.Atoi(q.Get("year"))
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c, err := s.Agent.Search(ctx, kind, strings.TrimSpace(q.Get("q")), year)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	for i := range c {
		c[i].Poster = metaPosterURL(c[i].Poster)
	}
	writeJSON(w, nonNil(c))
}

func (s *Server) refreshItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if err := s.Agent.Refresh(ctx, id); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) matchItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req struct{ Provider, ID string }
	if err := readJSON(r, &req); err != nil || req.Provider == "" || req.ID == "" {
		writeErr(w, 400, "provider and id required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if err := s.Agent.Match(ctx, id, req.Provider, req.ID); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) unmatchItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := s.Agent.Unmatch(id); err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) browseFS(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	p = filepath.Clean(p)
	ents, err := os.ReadDir(p)
	if err != nil {
		writeErr(w, 400, fsErr(p, err))
		return
	}
	dirs := []string{}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(p, e.Name())); err == nil && st.IsDir() {
				isDir = true
			}
		}
		if isDir {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	parent := filepath.Dir(p)
	writeJSON(w, map[string]any{"path": p, "parent": parent, "dirs": dirs})
}

// checkFS says whether Lex can read a folder and, if not, what stops it. The
// answer comes from the server because only it sees what playback will: its
// user, its mounts and its systemd sandbox.
func (s *Server) checkFS(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, pathaccess.Check(r.URL.Query().Get("path")))
}

// fsErr words a folder-browser failure for people rather than as a Go error.
func fsErr(p string, err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "There's no folder at " + p
	case errors.Is(err, os.ErrPermission):
		return "lex isn't allowed to read " + p
	}
	if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
		return p + " is a file, not a folder"
	}
	return "Can't open " + p + ": " + err.Error()
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.St.Users()
	writeList(w, users, err)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name, Password string
		IsAdmin        bool `json:"isAdmin"`
		libraryAccess
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u, err := s.St.CreateUser(req.Name, req.Password, req.IsAdmin)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.AllLibraries != nil {
		if err := s.St.SetLibraryAccess(u.ID, *req.AllLibraries, req.Libraries); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if u, err = s.St.User(u.ID); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req struct {
		Password string `json:"password"`
		IsAdmin  *bool  `json:"isAdmin"`
		libraryAccess
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	// Another admin has to do it, so an admin can't lock themselves out.
	if req.IsAdmin != nil && !*req.IsAdmin && id == userOf(r).ID {
		writeErr(w, 400, "you can't change your own role")
		return
	}
	if req.Password != "" {
		if err := s.St.SetPassword(id, req.Password); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.IsAdmin != nil {
		if err := s.St.SetAdmin(id, *req.IsAdmin); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.AllLibraries != nil {
		if err := s.St.SetLibraryAccess(id, *req.AllLibraries, req.Libraries); err != nil {
			notFoundOr500(w, err)
			return
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// libraryAccess is what a user may see: every library (allLibraries), or
// only libraries. Leaving allLibraries out keeps what they have.
type libraryAccess struct {
	AllLibraries *bool   `json:"allLibraries"`
	Libraries    []int64 `json:"libraries"`
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if id == userOf(r).ID {
		writeErr(w, 400, "you can't delete yourself")
		return
	}
	if err := s.St.DeleteUser(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	t, err := s.St.Tokens()
	s.markCurrent(r, t)
	writeList(w, t, err)
}

// markCurrent marks the caller's own session so the UI can say "This device".
func (s *Server) markCurrent(r *http.Request, t []store.TokenInfo) {
	if tok := s.token(r); tok != "" {
		id := store.DeviceID(tok)
		for i := range t {
			t[i].Current = t[i].Prefix == id
		}
	}
}

// myDevices lists the caller's own signed-in devices (any user).
func (s *Server) myDevices(w http.ResponseWriter, r *http.Request) {
	t, err := s.St.UserTokens(userOf(r).ID)
	s.markCurrent(r, t)
	writeList(w, t, err)
}

// deleteMyDevice signs out one of the caller's own devices.
func (s *Server) deleteMyDevice(w http.ResponseWriter, r *http.Request) {
	switch err := s.St.DeleteUserToken(userOf(r).ID, r.PathValue("prefix")); {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "this device is already signed out")
	case err != nil:
		writeErr(w, 400, err.Error())
	default:
		writeJSON(w, map[string]bool{"ok": true})
	}
}

// signOutOthers signs the caller out on every device but this one.
func (s *Server) signOutOthers(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.DeleteOtherTokens(userOf(r).ID, s.token(r))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]int64{"signedOut": n})
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if err := s.St.DeleteTokenPrefix(r.PathValue("prefix")); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) statsSystem(w http.ResponseWriter, r *http.Request) {
	snap := s.Stats.Snapshot()
	out := map[string]any{"snapshot": snap}
	// What is overloading the host right now (the same checks the player's
	// stats use), and how busy the drive under each storage path is.
	strains := snap.Strains()
	out["strains"] = strains
	out["driveWaits"] = s.driveWaits(strains)
	busy := map[string]float64{}
	for _, d := range snap.Disks {
		if v, ok := snap.DiskBusy[sysstats.Device(d.Path)]; ok {
			busy[d.Path] = v
		}
	}
	out["diskBusy"] = busy
	if r.URL.Query().Get("history") == "1" {
		out["history"] = s.Stats.History()
	}
	remux, tx := s.Sess.ActiveJobs()
	out["remuxJobs"], out["transcodeJobs"] = remux, tx
	out["cache"] = s.Cache.Status()
	writeJSON(w, out)
}

// driveWaits counts the plays that wait for one of the drives in strains: a
// busy drive is only a problem for viewers when there are any.
func (s *Server) driveWaits(strains []sysstats.Strain) int {
	n := 0
	if !slices.ContainsFunc(strains, func(x sysstats.Strain) bool { return x.Drive != "" }) {
		return n
	}
	for _, x := range s.Sess.Snapshot() {
		if x.Paused || !x.Client_.Buffering && x.DiskWait < 0.5 {
			continue
		}
		f, err := s.St.File(x.FileID)
		if err != nil {
			continue // live TV
		}
		dev := sysstats.Device(s.Cache.Peek(f))
		if slices.ContainsFunc(strains, func(x sysstats.Strain) bool { return x.Drive != "" && x.Drive == dev }) {
			n++
		}
	}
	return n
}

func (s *Server) statsSessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Sess.Snapshot())
}

func (s *Server) killSession(w http.ResponseWriter, r *http.Request) {
	if !s.Sess.Kill(r.PathValue("id")) {
		writeErr(w, 404, "this stream has already ended")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) statsLibrary(w http.ResponseWriter, r *http.Request) {
	st, err := s.St.LibraryStats()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, st)
}

// statsLibraryTitles lists the titles in one Library-stats category, e.g.
// ?dim=hdr&key=HDR10 or ?dim=audio&key=dts.
func (s *Server) statsLibraryTitles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.St.LibraryTitles(q.Get("dim"), q.Get("key"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, list)
}

func (s *Server) statsPlayback(w http.ResponseWriter, r *http.Request) {
	days := qInt(r, "days", 30)
	if days < 1 || days > 3650 {
		days = 30
	}
	tz := qInt(r, "tz", 0) // minutes east of UTC
	if tz < -14*60 || tz > 14*60 {
		tz = 0
	}
	st, err := s.St.PlaybackStats(days, tz)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, st)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	h, err := s.St.History(min(qInt(r, "limit", 100), 1000), qInt(r, "offset", 0))
	writeList(w, h, err)
}

func (s *Server) clearHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.St.ClearHistory(); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// logs sends the buffered log, oldest first; with ?since=<seq> only the
// lines after that one. The page polls every 3 s, and the whole buffer is
// up to about 200 KB.
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	lines := s.Log.Lines()
	if since := r.URL.Query().Get("since"); since != "" {
		n, err := strconv.ParseUint(since, 10, 64)
		if err != nil {
			writeErr(w, 400, "bad since")
			return
		}
		lines = s.Log.Since(n)
	}
	writeJSON(w, nonNil(lines))
}

func (s *Server) clearCache(w http.ResponseWriter, r *http.Request) {
	var req struct{ Kind string }
	readJSON(r, &req)
	switch req.Kind {
	case "subs":
		s.Subs.Clear()
	case "media":
		s.Cache.Clear()
	case "images":
		// Remove downloaded/resized images; they're re-fetched on demand.
		// Artwork uploaded with Edit details (edits.go) exists nowhere
		// else, so it stays.
		ents, _ := os.ReadDir(s.Images.Dir)
		for _, e := range ents {
			if isUpload(e.Name()) {
				continue
			}
			os.RemoveAll(filepath.Join(s.Images.Dir, e.Name()))
		}
	default:
		writeErr(w, 400, "kind must be subs, images or media")
		return
	}
	s.forgetSizes()
	writeJSON(w, map[string]bool{"ok": true})
}

// unmatchedTitles lists the movies and shows without a metadata match, with
// the folder or file name each was parsed from (often why it missed).
func (s *Server) unmatchedTitles(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.UnmatchedTitles()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for i := range list {
		list[i].Path = filepath.Base(list[i].Path)
	}
	writeJSON(w, list)
}

// unreadableFiles lists the files ffprobe couldn't read, with the error.
func (s *Server) unreadableFiles(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.UnreadableFiles()
	writeList(w, list, err)
}

// probeFile probes one file again now, rather than waiting for its retry
// delay, and answers with the outcome: {ok} or {ok:false, error}.
func (s *Server) probeFile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	f, err := s.St.File(id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	info, perr := s.Scanner.ProbeFile(ctx, f.Path)
	if perr != nil {
		if ctx.Err() == nil {
			s.St.SaveProbe(f.ID, nil, perr.Error())
		}
		s.Log.Warnf("probe %s: %v", f.Path, perr)
		writeJSON(w, map[string]any{"ok": false, "error": perr.Error()})
		return
	}
	if err := s.St.SaveProbe(f.ID, info, ""); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if s.Scanner.OnProbed != nil {
		s.Scanner.OnProbed(f, info)
	}
	s.Log.Infof("probe %s: readable now", filepath.Base(f.Path))
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) restartServer(w http.ResponseWriter, r *http.Request) {
	s.Updates.mu.Lock()
	defer s.Updates.mu.Unlock()
	if s.Updates.running {
		writeErr(w, 409, "An update is in progress.")
		return
	}
	if s.Restart == nil {
		writeErr(w, 503, "This server can’t be restarted from the browser")
		return
	}
	s.restartOnce.Do(func() { close(s.Restart) })
	writeJSON(w, map[string]bool{"ok": true})
}

// The old listener can still accept requests while playback drains.
func (s *Server) restartStatus(w http.ResponseWriter, r *http.Request) {
	select {
	case <-s.Restart:
		writeJSON(w, map[string]bool{"ready": false})
	default:
		writeJSON(w, map[string]bool{"ready": true})
	}
}
