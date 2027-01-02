// Package api wires HTTP routes to the library, metadata and streaming layers.
package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/cache"
	"lex/internal/identity"
	"lex/internal/intro"
	"lex/internal/library"
	"lex/internal/logx"
	"lex/internal/meta"
	"lex/internal/quiet"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/subsearch"
	"lex/internal/sysstats"
	"lex/internal/trickplay"
	"lex/internal/tv"
	"lex/internal/watch"
)

type Server struct {
	Updates Updates

	Restart     chan struct{} // closed on an admin restart request
	restartOnce sync.Once

	Version    string
	DataDir    string
	St         *store.Store
	Identity   *identity.Identity // read from St if nil
	Log        *logx.Logger
	Scanner    *library.Scanner
	Agent      *meta.Agent
	Images     *meta.ImageCache
	Subs       *stream.Subs
	Sess       *stream.Manager
	Stats      *sysstats.Sampler
	FF         stream.FFInfo
	subMu      sync.Mutex
	subsClient *subsearch.Client
	Cache      *cache.Cache
	Intro      *intro.Detector
	Trick      *trickplay.Generator
	Copies     *stream.Converter // for phones to keep
	Quiet      *quiet.Gate
	HLS        *stream.HLS
	TV         *tv.Guide // Live TV; New(St) if nil
	Web        fs.FS
	Watch      *watch.Watcher // library folder watching; nil in tests
	ListenAddr string         // -addr, used to suggest LAN webhook URLs

	static    map[string]*asset
	buildID   string // content hash of the UI files; assets are also served under /b/<buildID>/
	loginMu   sync.Mutex
	loginFail map[string]*failWindow
	proofs    proofLimit
	thumbSem  chan struct{}
	resizeSem chan struct{}
	wakes     chan struct{}           // reads waking a hard drive (wakeDrive)
	wakeRead  func(path string) error // readAnywhere; tests replace it
	live      restreams               // live channels being fetched
	screens   screenPlays
	// Files whose subtitle prefetch waits for their SSD cache copy
	// (prefetchSubs).
	subsAfterCacheMu sync.Mutex
	subsAfterCache   map[int64]bool
	backupMu         sync.Mutex // one backup at a time; guards backupErr
	backupErr        string     // why the last scheduled backup failed ("" if it didn't)
	sizesMu          sync.Mutex // guards sizes, sizesBusy
	sizes            cacheSizes // Settings › About's folder sizes (adminInfo)
	sizesBusy        bool       // a background refresh of sizes is running
}

// asset is one UI file. Files served as they are in the embedded UI keep
// no copy of their bytes on the heap (body is nil; they're read from src in
// s.Web); only the pages rewritten at startup keep theirs. Builds can embed
// packed copies. Otherwise gzip is made on first use or by warmGzip after
// startup.
type asset struct {
	body  []byte // nil: read src from s.Web
	src   string // path in s.Web, for files served unchanged
	size  int
	etag  string
	ctype string

	packed []packedAsset
	gzip   bool // worth compressing (text, wasm)
	gzOnce sync.Once
	gz     []byte // nil: not compressed, or no smaller
}

type failWindow struct {
	n     int
	start time.Time
}

type ctxKey int

const userKey ctxKey = 1

func (s *Server) Handler() (http.Handler, error) {
	s.loginFail = map[string]*failWindow{}
	s.thumbSem = make(chan struct{}, 1)
	s.resizeSem = make(chan struct{}, 2)
	s.wakes = make(chan struct{}, maxWakes)
	if s.wakeRead == nil {
		s.wakeRead = readAnywhere
	}
	if s.Identity == nil {
		var err error
		if s.Identity, err = identity.Load(s.St); err != nil {
			return nil, err
		}
	}
	if s.TV == nil {
		s.TV = tv.New(s.St)
	}
	if s.TV.Dir == "" && s.DataDir != "" {
		s.TV.Dir = filepath.Join(s.DataDir, "livetv")
	}
	if err := s.loadStatic(); err != nil {
		return nil, err
	}
	go s.warmGzip(s.static)
	mux := http.NewServeMux()

	// Public
	mux.HandleFunc("GET /api/public/info", s.publicInfo)
	mux.HandleFunc("GET /api/public/proof", s.proof)
	mux.HandleFunc("POST /api/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	// Sonarr/Radarr let the user pick POST or PUT for webhooks.
	mux.HandleFunc("POST /api/webhook/scan", s.webhookScan)
	mux.HandleFunc("PUT /api/webhook/scan", s.webhookScan)

	// Signed-in users
	u := func(h http.HandlerFunc) http.Handler { return s.auth(h, false) }
	mux.Handle("GET /api/me", u(s.me))
	mux.Handle("POST /api/connection/download", u(connectionDownload))
	mux.Handle("PUT /api/me/prefs", u(s.savePrefs))
	mux.Handle("PATCH /api/me/prefs", u(s.patchPrefs))
	mux.Handle("PUT /api/me/password", u(s.changePassword))
	mux.Handle("GET /api/me/devices", u(s.myDevices))
	mux.Handle("DELETE /api/me/devices", u(s.signOutOthers))
	mux.Handle("DELETE /api/me/devices/{prefix}", u(s.deleteMyDevice))
	mux.Handle("GET /api/libraries", u(s.libraries))
	mux.Handle("GET /api/home", u(s.home))
	mux.Handle("GET /api/items", u(s.listItems))
	mux.Handle("GET /api/genres", u(s.genres))
	mux.Handle("GET /api/letters", u(s.letters))
	mux.Handle("GET /api/search", u(s.search))
	mux.Handle("GET /api/items/{id}", u(s.itemDetail))
	mux.Handle("GET /api/items/{id}/children", u(s.itemChildren))
	mux.Handle("GET /api/items/{id}/missing", u(s.missingEpisodes))
	mux.Handle("GET /api/items/{id}/shuffle", u(s.shuffle))
	mux.Handle("GET /api/items/{id}/lines", u(s.itemLines))
	mux.Handle("GET /api/items/{id}/image/{kind}", u(s.itemImage))
	mux.Handle("GET /api/items/{id}/cast/{index}/image", u(s.castImage))
	mux.Handle("POST /api/items/{id}/played", u(s.setPlayed))
	mux.Handle("DELETE /api/items/{id}/progress", u(s.clearProgress))
	mux.Handle("POST /api/items/{id}/offline", u(s.offlineProgress))
	mux.Handle("POST /api/items/{id}/favorite", u(s.setFavorite))
	mux.Handle("POST /api/items/{id}/watchlist", u(s.setWatchlist))
	mux.Handle("GET /api/watchlist", u(s.watchlist))
	mux.Handle("GET /api/favorites", u(s.favorites))
	mux.Handle("GET /api/playlists", u(s.listPlaylists))
	mux.Handle("POST /api/playlists", u(s.createPlaylist))
	mux.Handle("GET /api/playlists/{id}", u(s.playlist))
	mux.Handle("PUT /api/playlists/{id}", u(s.updatePlaylist))
	mux.Handle("DELETE /api/playlists/{id}", u(s.deletePlaylist))
	mux.Handle("POST /api/playlists/{id}/items", u(s.addToPlaylist))
	mux.Handle("GET /api/collections/{id}", u(s.collection))
	mux.Handle("GET /api/person", u(s.person))
	mux.Handle("GET /api/tv", u(s.liveTV(s.tvGuide)))
	mux.Handle("GET /api/tv/logo", u(s.tvLogo))
	mux.Handle("GET /api/tv/{id}", u(s.liveTV(s.tvChannel)))
	mux.Handle("GET /api/tv/{id}/stream", u(s.liveTV(s.tvStream)))
	mux.Handle("GET /api/tv/{id}/stream/info", u(s.liveTV(s.tvStreamInfo)))
	mux.Handle("POST /api/playback/plan", u(s.plan))
	mux.Handle("GET /api/screens", u(s.listScreens))
	mux.Handle("GET /api/screens/playing", u(s.playingScreens))
	mux.HandleFunc("GET /api/screens/file/{id}", s.screenFile)
	mux.HandleFunc("GET /api/screens/art/{id}", s.screenArt)
	mux.Handle("POST /api/screens/{id}/play", u(s.playOnScreen))
	mux.Handle("POST /api/screens/{id}/control", u(s.controlScreen))
	mux.Handle("POST /api/items/{id}/compat", u(s.itemCompat))
	mux.Handle("GET /api/playback/slots", u(s.slots))
	mux.Handle("POST /api/playback/progress", u(s.progress))
	mux.Handle("POST /api/playback/stop", u(s.stopPlayback))
	mux.Handle("POST /api/playback/event", u(s.playbackEvent))
	// Media a Cast receiver loads: by stream key too (keyAuth).
	mux.Handle("GET /api/files/{id}/direct", s.keyAuth(s.direct))
	mux.Handle("HEAD /api/files/{id}/direct", s.keyAuth(s.direct))
	mux.HandleFunc("OPTIONS /api/files/{id}/direct", mediaPreflight)
	// Play links for outside players (playlink.go). {name} is the file's
	// name, so the player can show it and tell the format from it.
	mux.Handle("POST /api/files/{id}/link", u(s.playLink))
	mux.Handle("GET /api/files/{id}/download/{name}", u(s.download)) // and HEAD
	mux.Handle("POST /api/files/{id}/convert", u(s.convert))
	mux.Handle("GET /api/files/{id}/converted", u(s.converted)) // and HEAD
	mux.Handle("DELETE /api/files/{id}/converted", u(s.dropConverted))
	mux.Handle("GET /api/files/{id}/direct/{name}", s.linkAuth(s.direct))
	mux.Handle("HEAD /api/files/{id}/direct/{name}", s.linkAuth(s.direct))
	mux.Handle("GET /api/files/{id}/stream", u(s.streamFile))
	mux.Handle("POST /api/files/{id}/wake", u(s.wakeFile))
	mux.Handle("GET /api/files/{id}/subs/{idx}", s.subtitleAuth(s.subtitle))
	mux.HandleFunc("OPTIONS /api/files/{id}/subs/{idx}", mediaPreflight)
	mux.Handle("GET /api/files/{id}/subsearch", u(s.subSearch))
	mux.Handle("POST /api/files/{id}/subsearch", u(s.subDownload))
	mux.Handle("DELETE /api/files/{id}/subs/{idx}", u(s.subDelete))
	mux.Handle("GET /api/files/{id}/fonts", u(s.fonts))
	mux.Handle("GET /api/files/{id}/trickplay", u(s.trickMeta))
	mux.Handle("GET /api/files/{id}/thumb", u(s.extraThumb))
	mux.Handle("GET /api/files/{id}/hls/index.m3u8", s.keyAuth(s.hlsPlaylist))
	mux.Handle("GET /api/files/{id}/hls/master.m3u8", s.keyAuth(s.hlsMaster))
	mux.Handle("GET /api/files/{id}/hls/init.mp4", s.keyAuth(s.hlsSegment))
	mux.Handle("GET /api/files/{id}/hls/seg/{n}", s.keyAuth(s.hlsSegment))
	mux.HandleFunc("OPTIONS /api/files/{id}/hls/{rest...}", mediaPreflight)
	mux.Handle("GET /api/files/{id}/trickplay/{n}", u(s.trickSheet))
	mux.Handle("GET /api/files/{id}/fonts/{name}", u(s.font))

	// Admin
	a := func(h http.HandlerFunc) http.Handler { return s.auth(h, true) }
	mux.Handle("GET /api/admin/config", a(s.getConfig))
	mux.Handle("POST /api/admin/screens", a(s.addScreen))
	mux.Handle("DELETE /api/admin/screens/{id}", a(s.removeScreen))
	mux.Handle("PUT /api/admin/config", a(s.putConfig))
	mux.Handle("GET /api/admin/update", a(s.updateStatus))
	mux.Handle("POST /api/admin/update/check", a(s.checkUpdate))
	mux.Handle("POST /api/admin/update", a(s.installUpdate))
	mux.Handle("POST /api/admin/restart", a(s.restartServer))
	mux.Handle("GET /api/admin/restart", a(s.restartStatus))
	mux.Handle("GET /api/admin/info", a(s.adminInfo))
	mux.Handle("POST /api/admin/arr/{app}/status", a(s.arrStatus))
	mux.Handle("POST /api/admin/arr/{app}/connect", a(s.arrConnect))
	mux.Handle("GET /api/admin/tv", a(s.tvAdmin))
	mux.Handle("PUT /api/admin/tv", a(s.tvAdminEdit))
	mux.Handle("POST /api/admin/tv/channels", a(s.tvChannelCreate))
	mux.Handle("PUT /api/admin/tv/channels/{id}", a(s.tvChannelUpdate))
	mux.Handle("DELETE /api/admin/tv/channels/{id}", a(s.tvChannelDelete))
	mux.Handle("POST /api/admin/tv/preview", a(s.tvPreview))
	mux.Handle("POST /api/admin/tv/streams", a(s.tvStreamsAdd))
	mux.Handle("PUT /api/admin/tv/streams/{id}", a(s.tvStreamUpdate))
	mux.Handle("DELETE /api/admin/tv/streams/{id}", a(s.tvStreamDelete))
	mux.Handle("POST /api/admin/tv/streams/probe", a(s.tvStreamProbe))
	mux.Handle("PUT /api/admin/tv/sources", a(s.tvSourcesSave))
	mux.Handle("POST /api/admin/tv/files", a(s.tvUpload))
	mux.Handle("GET /api/admin/tv/sources/{id}/channels", a(s.tvSourceChannels))
	mux.Handle("GET /api/admin/libraries", a(s.adminLibraries))
	mux.Handle("POST /api/admin/libraries", a(s.createLibrary))
	mux.Handle("PUT /api/admin/libraries/{id}", a(s.updateLibrary))
	mux.Handle("DELETE /api/admin/libraries/{id}", a(s.deleteLibrary))
	mux.Handle("POST /api/admin/scan", a(s.scan))
	mux.Handle("GET /api/admin/tasks", a(s.tasks))
	mux.Handle("POST /api/admin/metadata/refresh", a(s.refreshAllMetadata))
	mux.Handle("GET /api/admin/metadata/search", a(s.metaSearch))
	mux.Handle("GET /api/admin/metadata/poster", a(s.metadataPoster))
	mux.Handle("POST /api/items/{id}/refresh", a(s.refreshItem))
	mux.Handle("POST /api/items/{id}/match", a(s.matchItem))
	mux.Handle("POST /api/items/{id}/unmatch", a(s.unmatchItem))
	mux.Handle("PUT /api/items/{id}/details", a(s.editDetails))
	mux.Handle("PUT /api/items/{id}/image/{kind}", a(s.uploadArtwork))
	mux.Handle("GET /api/admin/fs", a(s.browseFS))
	mux.Handle("GET /api/admin/fs/check", a(s.checkFS))
	mux.Handle("GET /api/admin/users", a(s.listUsers))
	mux.Handle("POST /api/admin/users", a(s.createUser))
	mux.Handle("PUT /api/admin/users/{id}", a(s.updateUser))
	mux.Handle("DELETE /api/admin/users/{id}", a(s.deleteUser))
	mux.Handle("GET /api/admin/devices", a(s.listDevices))
	mux.Handle("DELETE /api/admin/devices/{prefix}", a(s.deleteDevice))
	mux.Handle("GET /api/admin/stats/system", a(s.statsSystem))
	mux.Handle("GET /api/admin/stats/sessions", a(s.statsSessions))
	mux.Handle("DELETE /api/admin/sessions/{id}", a(s.killSession))
	mux.Handle("GET /api/admin/stats/library", a(s.statsLibrary))
	mux.Handle("GET /api/admin/stats/library/titles", a(s.statsLibraryTitles))
	mux.Handle("GET /api/admin/stats/library/unmatched", a(s.unmatchedTitles))
	mux.Handle("GET /api/admin/stats/library/unreadable", a(s.unreadableFiles))
	mux.Handle("POST /api/admin/files/{id}/probe", a(s.probeFile))
	mux.Handle("POST /api/admin/compat", a(s.compat))
	mux.Handle("POST /api/admin/compat/titles", a(s.compatTitles))
	mux.Handle("GET /api/admin/stats/playback", a(s.statsPlayback))
	mux.Handle("GET /api/admin/history", a(s.history))
	mux.Handle("DELETE /api/admin/history", a(s.clearHistory))
	mux.Handle("GET /api/admin/logs", a(s.logs))
	mux.Handle("GET /api/admin/report", a(s.report))
	mux.Handle("POST /api/admin/cache/clear", a(s.clearCache))
	mux.Handle("GET /api/admin/backups", a(s.listBackups))
	mux.Handle("POST /api/admin/backups", a(s.createBackup))
	mux.Handle("GET /api/admin/backups/{name}", a(s.downloadBackup))
	mux.Handle("DELETE /api/admin/backups/{name}", a(s.deleteBackup))
	mux.Handle("GET /api/admin/cache", a(s.cacheStatus))
	mux.Handle("POST /api/admin/cache/items/{id}", a(s.cacheItem))
	mux.Handle("DELETE /api/admin/cache/items/{id}", a(s.uncacheItem))
	mux.Handle("POST /api/admin/intro/scan", a(s.introScan))
	mux.Handle("POST /api/items/{id}/intro/reset", a(s.introReset))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	mux.HandleFunc("/", s.serveStatic)
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusForbidden, "cross-origin request rejected")
	}))
	return s.middleware(csrf.Handler(mux)), nil
}

// connectionDownload measures delivery from this server, without reading
// media or starting a playback job. POST keeps prefetchers from running it.
func connectionDownload(w http.ResponseWriter, r *http.Request) {
	const size = 4 << 20
	block := make([]byte, 64<<10)
	rand.Read(block)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("Content-Length", strconv.Itoa(size))
	for sent := 0; sent < size && r.Context().Err() == nil; sent += len(block) {
		if _, err := w.Write(block); err != nil {
			return
		}
	}
}

// ---- middleware ----

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		// The Google Cast sender SDK (web/static/js/cast.js) is the only
		// outside script: its loader and the framework it pulls in.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' "+castScripts+"; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				s.Log.Errorf("panic %s %s: %v", r.Method, r.URL.Path, rec)
				writeErr(w, 500, "internal error")
			}
		}()
		// API responses may get gzip; gzipWriter only compresses text-like
		// content types, so images and media pass through untouched. Of
		// the file routes only subtitles and fonts qualify (big files among
		// them come from a cached gzip copy: serveCompressible).
		if strings.HasPrefix(r.URL.Path, "/api/") && (!strings.HasPrefix(r.URL.Path, "/api/files/") || compressibleFileRoute(r.URL.Path)) &&
			acceptsGzip(r) {
			gw := &gzipWriter{ResponseWriter: w}
			defer gw.Close()
			w = gw
		}
		if slowExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		next.ServeHTTP(w, r)
		if d := time.Since(start); d > slowRequest {
			// The path only: queries can carry tokens.
			s.Log.Warnf("slow request: %s %s took %s", r.Method, r.URL.Path, d.Round(time.Millisecond))
		}
	})
}

// castScripts are the script paths the Cast sender SDK loads from: its
// loader, the framework and Chrome's own sender parts.
const castScripts = "https://www.gstatic.com/cv/js/sender/v1/ https://www.gstatic.com/cast/sdk/libs/sender/ https://www.gstatic.com/eureka/clank/"

// compressibleFileRoute: /api/files/{id}/subs/{idx} and the fonts.
func compressibleFileRoute(p string) bool {
	rest := strings.TrimPrefix(p, "/api/files/")
	_, sub, _ := strings.Cut(rest, "/")
	return strings.HasPrefix(sub, "subs/") || sub == "fonts" || strings.HasPrefix(sub, "fonts/")
}

// slowRequest is how long a request may take before it's logged as slow.
const slowRequest = time.Second

// slowExempt lists the routes that are long by design: media and Live TV
// streams, subtitle extraction and search, uploads and downloads, and TVs.
func slowExempt(p string) bool {
	if rest, ok := strings.CutPrefix(p, "/api/files/"); ok {
		_, sub, _ := strings.Cut(rest, "/")
		return sub != "fonts" && sub != "trickplay" && sub != "thumb" && sub != "link"
	}
	if rest, ok := strings.CutPrefix(p, "/api/tv/"); ok {
		return strings.Contains(rest, "/stream")
	}
	switch {
	case p == "/api/screens", strings.HasPrefix(p, "/api/screens/"): // waits for TVs to answer
	case p == "/api/admin/screens", strings.HasPrefix(p, "/api/admin/backups/"), p == "/api/admin/backups", p == "/api/admin/tv/files",
		p == "/api/admin/tv/preview", p == "/api/admin/tv/streams/probe", p == "/api/admin/tv/sources",
		strings.HasPrefix(p, "/api/admin/files/"), strings.HasPrefix(p, "/api/admin/compat"),
		strings.HasPrefix(p, "/api/admin/arr/"), p == "/api/admin/metadata/search", p == "/api/admin/report",
		strings.HasSuffix(p, "/refresh"), strings.HasSuffix(p, "/match"), strings.HasSuffix(p, "/compat"),
		strings.HasSuffix(p, "/lines"), p == "/api/webhook/scan", p == "/api/connection/download":
		return true
	}
	return false
}

var gzPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, 5); return w }}

type gzipWriter struct {
	http.ResponseWriter
	gz      *gzip.Writer
	started bool
	skip    bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if !g.started {
		g.started = true
		if code == http.StatusNoContent || code == http.StatusNotModified || code == http.StatusPartialContent ||
			g.Header().Get("Content-Encoding") != "" || !compressible(g.Header().Get("Content-Type")) {
			g.skip = true
		} else {
			g.Header().Del("Content-Length")
			g.Header().Set("Content-Encoding", "gzip")
			g.Header().Add("Vary", "Accept-Encoding")
			g.gz = gzPool.Get().(*gzip.Writer)
			g.gz.Reset(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

// compressible reports whether a response of this Content-Type is worth
// gzipping: JSON and text yes, images and media (already compressed) no.
func compressible(contentType string) bool {
	ct, _, _ := strings.Cut(contentType, ";")
	ct = strings.ToLower(strings.TrimSpace(ct))
	switch {
	case strings.HasPrefix(ct, "text/"), strings.HasSuffix(ct, "json"), strings.HasSuffix(ct, "+xml"),
		ct == "application/javascript", ct == "application/xml", ct == "font/ttf", ct == "font/otf",
		ct == "application/vnd.apple.mpegurl", ct == "application/x-mpegurl":
		return true
	}
	return false
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.started {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(200)
	}
	if g.skip || g.gz == nil {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

// Unwrap lets http.ResponseController reach the connection (deadlines).
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) Close() {
	if g.gz != nil {
		g.gz.Close()
		gzPool.Put(g.gz)
		g.gz = nil
	}
}

func (g *gzipWriter) Flush() {
	if g.gz != nil {
		g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) token(r *http.Request) string {
	if c, err := r.Cookie("lex_token"); err == nil && c.Value != "" {
		return c.Value
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if t := r.Header.Get("X-Lex-Token"); t != "" {
		return t
	}
	return ""
}

func (s *Server) auth(next http.HandlerFunc, admin bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.St.TokenUser(s.token(r))
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if admin && !u.IsAdmin {
			writeErr(w, http.StatusForbidden, "admin only")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func userOf(r *http.Request) *store.User {
	u, _ := r.Context().Value(userKey).(*store.User)
	return u
}

func peerIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host
}

// Only explicitly configured proxy peers may supply client identity or TLS headers.
func (s *Server) trustedProxy(r *http.Request) bool {
	cfg := s.St.Config()
	return cfg.TrustProxy && inCIDRs(cfg.TrustedProxies, net.ParseIP(peerIP(r)))
}

func inCIDRs(list string, ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, cidr := range strings.Split(list, ",") {
		if _, network, err := net.ParseCIDR(strings.TrimSpace(cidr)); err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
}

// clientIP identifies the client. Behind a trusted proxy it walks
// X-Forwarded-For from the right: each proxy appends the address it saw, so
// the rightmost entry that isn't itself a trusted proxy is the first one a
// client couldn't forge. Entries to its left, and headers such as X-Real-IP
// or CF-Connecting-IP that proxies often pass through untouched, are ignored.
func (s *Server) clientIP(r *http.Request) string {
	peer := peerIP(r)
	if !s.trustedProxy(r) {
		return peer
	}
	proxies := s.St.Config().TrustedProxies
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(v, ",")...)
	}
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if host, _, err := net.SplitHostPort(hop); err == nil {
			hop = host
		}
		ip := net.ParseIP(hop)
		if ip == nil {
			// Unreadable hop: nothing left of it can be trusted.
			break
		}
		client = ip.String()
		if !inCIDRs(proxies, ip) {
			break
		}
	}
	return client
}

func (s *Server) isRemote(ipStr string) bool {
	return !inCIDRs(s.St.Config().LocalNetworks, net.ParseIP(ipStr))
}

// remote reports whether r comes from outside the local networks.
func (s *Server) remote(r *http.Request) bool { return s.isRemote(s.clientIP(r)) }

func (s *Server) isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (s.trustedProxy(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	// Encode writes nothing when v can't be encoded, so say so rather than
	// answer 200 with an empty body.
	var bad *json.UnsupportedValueError
	if err := enc.Encode(v); errors.As(err, &bad) {
		writeErr(w, 500, "could not encode the answer: "+err.Error())
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeErrJSON(w, code, map[string]any{"error": msg})
}

// writeErrJSON sends an error whose body says more than the message, such
// as a code the client words it by.
func writeErrJSON(w http.ResponseWriter, code int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(body)
}

// nonNil is v, or an empty slice for nil, so it encodes as [] not null.
func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// writeList answers a list lookup: 500 if it failed, else the list.
func writeList[T any](w http.ResponseWriter, v []T, err error) {
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, nonNil(v))
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(b) > 1<<20 {
		return errors.New("request body too large")
	}
	return json.Unmarshal(b, v)
}

func pathID(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}

func qInt(r *http.Request, k string, d int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return d
}

func notFoundOr500(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "not found")
		return
	}
	writeErr(w, 500, err.Error())
}

// userErr is a request the server won't carry out; it says why.
type userErr string

func (e userErr) Error() string { return string(e) }

// writeUserErr answers a failed change: 400 with the reason for a userErr,
// 404 for something missing, else 500.
func writeUserErr(w http.ResponseWriter, err error) {
	var bad userErr
	if errors.As(err, &bad) {
		writeErr(w, 400, string(bad))
		return
	}
	notFoundOr500(w, err)
}

// ---- static files ----

func (s *Server) loadStatic() error {
	s.static = map[string]*asset{}
	err := fs.WalkDir(s.Web, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && p == "packed" {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(s.Web, p)
		if err != nil {
			return err
		}
		a := newAsset(p, b)
		a.src = p
		if a.gzip {
			for _, enc := range []string{"br", "gzip"} {
				file := "packed/" + p + "." + enc
				if info, err := fs.Stat(s.Web, file); err == nil && info.Size() > 0 && info.Size() < int64(a.size) {
					a.packed = append(a.packed, packedAsset{enc, file, info.Size()})
					if enc == "gzip" {
						a.gzip = false
					}
				}
			}
		}
		s.static["/"+p] = a
		return nil
	})
	if err != nil {
		return err
	}
	s.buildID = s.computeBuildID()
	s.preloadModules()
	s.versionPages()
	if err := s.stampServiceWorker(); err != nil {
		return err
	}
	// Drop the copies read above: those files are served from s.Web.
	for _, a := range s.static {
		if a.src != "" {
			a.body = nil
		}
	}
	return nil
}

// assetBytes returns an asset's content.
func (s *Server) assetBytes(a *asset) ([]byte, error) {
	if a.body != nil || a.src == "" {
		return a.body, nil
	}
	return fs.ReadFile(s.Web, a.src)
}

// gzipLevel compresses the UI. BestCompression took 1.6 s of the Pi's
// 2.4 s startup for about 2 KB less than the default.
const gzipLevel = gzip.DefaultCompression

// assetGzip returns the asset's gzip copy, making it on first use. nil
// means send it as it is.
func (s *Server) assetGzip(a *asset) []byte {
	if !a.gzip {
		return nil
	}
	a.gzOnce.Do(func() {
		b, err := s.assetBytes(a)
		if err != nil {
			return
		}
		var buf bytes.Buffer
		gz, _ := gzip.NewWriterLevel(&buf, gzipLevel)
		gz.Write(b)
		gz.Close()
		if buf.Len() < len(b) {
			a.gz = bytes.Clone(buf.Bytes())
		}
	})
	return a.gz
}

// warmGzip compresses the UI in the background after startup, one file at a
// time, so the first visitors rarely wait for it.
func (s *Server) warmGzip(static map[string]*asset) {
	list := make([]*asset, 0, len(static))
	for _, a := range static {
		list = append(list, a)
	}
	// The shell first, the big wasm bundles last.
	slices.SortFunc(list, func(a, b *asset) int { return a.size - b.size })
	for _, a := range list {
		s.assetGzip(a)
	}
}

// Long-lived caching (#66). Every file is also served under
// /b/<build id>/<path>, where the build id is a hash of all the UI files, as
// immutable: the browser keeps it for a year without asking again. The HTML
// pages load the stylesheet and modules from there, and the modules import
// each other (and the wasm bundles) by relative paths, so the whole graph
// stays under the same prefix. A new build gets a new prefix; only the
// pages and sw.js are revalidated on each load.
const buildPrefix = "/b/"

// computeBuildID hashes every UI file (and nothing else), so an unchanged UI
// keeps its id across restarts and server-only releases.
func (s *Server) computeBuildID() string {
	paths := make([]string, 0, len(s.static))
	for p := range s.static {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	h := sha1.New()
	for _, p := range paths {
		io.WriteString(h, p+"\x00"+s.static[p].etag+"\x00")
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}

// versioned is p under this build's prefix.
func (s *Server) versioned(p string) string { return buildPrefix + s.buildID + p }

// isVersionedAsset reports whether p is loaded from the build prefix: the
// stylesheet and scripts. Icons, the manifest and the pages keep fixed URLs.
func isVersionedAsset(p string) bool {
	return strings.HasPrefix(p, "/js/") || strings.HasPrefix(p, "/css/") || strings.HasPrefix(p, "/vendor/")
}

// versionPages points the HTML pages' stylesheet, script and modulepreload
// URLs at the build prefix.
func (s *Server) versionPages() {
	for _, page := range []string{"/index.html", "/offline.html"} {
		a := s.static[page]
		if a == nil {
			continue
		}
		body := a.body
		for _, dir := range []string{"/js/", "/css/", "/vendor/"} {
			body = bytes.ReplaceAll(body, []byte(`="`+dir), []byte(`="`+s.versioned(dir)))
		}
		s.static[page] = newAsset(page[1:], body)
	}
}

var (
	// entryModuleRe finds the page's module script; staticImportRe the
	// specifier of each static import or re-export. In minified release
	// bundles these can be adjacent, with no spaces around braces or quotes.
	// Leave dynamic import() calls alone: those load on demand.
	entryModuleRe  = regexp.MustCompile(`<script type="module" src="([^"]+)"></script>`)
	staticImportRe = regexp.MustCompile(`(?m)(?:^|;)\s*(?:import|export)\b\s*(?:[^'";]*?\bfrom\s*)?['"]([^'"]+)['"]`)
)

// moduleGraph lists the modules entry imports statically, directly or
// through other modules, in the order found (entry itself left out).
func (s *Server) moduleGraph(entry string) []string {
	seen := map[string]bool{entry: true}
	var out []string
	for queue := []string{entry}; len(queue) > 0; queue = queue[1:] {
		a := s.static[queue[0]]
		if a == nil {
			continue
		}
		for _, m := range staticImportRe.FindAllSubmatch(a.body, -1) {
			spec := string(m[1])
			if !strings.HasPrefix(spec, "/") {
				spec = path.Join(path.Dir(queue[0]), spec)
			}
			if seen[spec] || s.static[spec] == nil {
				continue
			}
			seen[spec] = true
			out = append(out, spec)
			queue = append(queue, spec)
		}
	}
	return out
}

// preloadModules adds a modulepreload link to index.html for every module
// the page's script imports. The browser can request shared release chunks
// or individual development modules in one round trip.
//
// The player loads on demand, so its modules can't be preloaded with the
// page. Its graph goes in a <meta name="lex-player-modules"> instead (this
// build's URLs, space-separated), and player-loader.js adds the links when
// it starts the download.
func (s *Server) preloadModules() {
	index := s.static["/index.html"]
	if index == nil {
		return
	}
	loc := entryModuleRe.FindSubmatchIndex(index.body)
	if loc == nil {
		return
	}
	var links bytes.Buffer
	entry := string(index.body[loc[2]:loc[3]])
	graph := s.moduleGraph(entry)
	for _, m := range graph {
		links.WriteString(`<link rel="modulepreload" href="` + html.EscapeString(m) + `">` + "\n")
	}
	if s.static[playerModule] != nil {
		var lazy []string
		for _, m := range append([]string{playerModule}, s.moduleGraph(playerModule)...) {
			if m != entry && !slices.Contains(graph, m) && isVersionedAsset(m) {
				lazy = append(lazy, s.versioned(m))
			}
		}
		links.WriteString(`<meta name="lex-player-modules" content="` + html.EscapeString(strings.Join(lazy, " ")) + `">` + "\n")
	}
	if links.Len() == 0 {
		return
	}
	body := slices.Concat(index.body[:loc[0]], links.Bytes(), index.body[loc[0]:])
	s.static["/index.html"] = newAsset("index.html", body)
}

// playerModule is the player's entry module, loaded on demand.
const playerModule = "/js/player.js"

func newAsset(p string, b []byte) *asset {
	sum := sha1.Sum(b)
	a := &asset{body: b, size: len(b), etag: `"` + hex.EncodeToString(sum[:8]) + `"`, ctype: mime.TypeByExtension(path.Ext(p))}
	if path.Ext(p) == ".woff2" { // not in Go's built-in table; system mime.types may lack it
		a.ctype = "font/woff2"
	}
	if a.ctype == "" {
		a.ctype = "application/octet-stream"
	}
	if strings.HasPrefix(a.ctype, "text/") || strings.Contains(a.ctype, "javascript") || strings.Contains(a.ctype, "json") || strings.Contains(a.ctype, "svg") ||
		a.ctype == "application/wasm" {
		a.gzip = true
	}
	return a
}

// swBuildMarker is replaced in sw.js with this build's version and shell list.
const swBuildMarker = "/*LEX_BUILD*/null"

// offlineRefRe finds the files offline.html loads: it marks them with an
// ?offline query, which is how the service worker tells them apart from the
// app's own requests for the same files.
var offlineRefRe = regexp.MustCompile(`(?:href|src)="([^"?]+)\?offline"`)

// shellPaths lists the files the service worker precaches: the offline page
// and the files it loads (from this build's prefix). Nothing else is cached:
// the app's own files are immutable and stay in the browser's HTTP cache.
func (s *Server) shellPaths() []string {
	shell := []string{"/offline.html"}
	if a := s.static["/offline.html"]; a != nil {
		for _, m := range offlineRefRe.FindAllSubmatch(a.body, -1) {
			p := string(m[1])
			if s.static[strings.TrimPrefix(p, buildPrefix+s.buildID)] != nil && !slices.Contains(shell, p) {
				shell = append(shell, p)
			}
		}
	}
	slices.Sort(shell[1:])
	return shell
}

// stampServiceWorker writes the build into sw.js: a version derived from the
// server version and the shell files' paths (which carry the build id) and
// hashes, so any UI change installs a
// new worker (and cache), and the list of files to precache.
func (s *Server) stampServiceWorker() error {
	sw := s.static["/sw.js"]
	if sw == nil {
		return nil
	}
	if !bytes.Contains(sw.body, []byte(swBuildMarker)) {
		return errors.New("sw.js: build marker missing")
	}
	shell := s.shellPaths()
	h := sha1.New()
	io.WriteString(h, s.Version)
	for _, p := range shell {
		if a := s.static[strings.TrimPrefix(p, buildPrefix+s.buildID)]; a != nil {
			io.WriteString(h, "\x00"+p+"\x00"+a.etag)
		}
	}
	build, err := json.Marshal(struct {
		Version string   `json:"version"`
		Shell   []string `json:"shell"`
	}{hex.EncodeToString(h.Sum(nil)[:6]), shell})
	if err != nil {
		return err
	}
	s.static["/sw.js"] = newAsset("sw.js", bytes.Replace(sw.body, []byte(swBuildMarker), build, 1))
	return nil
}

type packedAsset struct {
	encoding, file string
	size           int64
}

// An explicit weight overrides the wildcard.
func staticWeights(header string) map[string]float64 {
	weights := make(map[string]float64)
	for _, part := range strings.Split(header, ",") {
		name, params, ok := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if ok {
			key, value, _ := strings.Cut(strings.TrimSpace(params), "=")
			n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || !strings.EqualFold(strings.TrimSpace(key), "q") || !(n >= 0 && n <= 1) {
				n = 0
			}
			q = n
		}
		weights[strings.ToLower(strings.TrimSpace(name))] = q
	}
	for _, name := range []string{"br", "gzip"} {
		if _, ok := weights[name]; !ok {
			weights[name] = weights["*"]
		}
	}
	return weights
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		writeErr(w, 405, "method not allowed")
		return
	}
	p := r.URL.Path
	// /b/<build id>/<path>: this build's files are immutable. A page from an
	// older build may still ask for its own id; it gets today's file, but
	// without the long cache, so the stale combination doesn't stick.
	immutable := false
	if rest, found := strings.CutPrefix(p, buildPrefix); found {
		id, file, _ := strings.Cut(rest, "/")
		file = "/" + file
		if !isVersionedAsset(file) {
			http.NotFound(w, r)
			return
		}
		immutable = id == s.buildID
		p = file
	}
	a, ok := s.static[p]
	if !ok && path.Ext(p) != "" {
		// A missing file (e.g. iOS probing /apple-touch-icon.png) is a 404,
		// not the app shell: the UI routes with the hash, never the path.
		http.NotFound(w, r)
		return
	}
	if !ok || p == "/" {
		// SPA: unknown paths get the app shell.
		a = s.static["/index.html"]
		if a == nil {
			http.NotFound(w, r)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	if immutable {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	h.Add("Vary", "Accept-Encoding")
	// Validate only after selecting an acceptable representation.
	unchanged := func(encoding string) bool {
		tag := a.etag
		if encoding != "" {
			h.Set("Content-Encoding", encoding)
			tag = strings.TrimSuffix(tag, `"`) + "-" + encoding + `"`
		}
		h.Set("ETag", tag)
		if r.Header.Get("If-None-Match") != tag {
			return false
		}
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	weights := staticWeights(strings.Join(r.Header.Values("Accept-Encoding"), ","))
	// Identity is an implicit fallback unless explicitly weighted or excluded.
	identity, explicit := weights["identity"]
	wildcard, hasWildcard := weights["*"]
	forbidIdentity := explicit && identity == 0 || !explicit && hasWildcard && wildcard == 0
	var best packedAsset
	for _, variant := range a.packed {
		q := weights[variant.encoding]
		if q > 0 && q >= identity && (best.size == 0 || q > weights[best.encoding] || q == weights[best.encoding] && variant.size < best.size) {
			best = variant
		}
	}
	if best.size > 0 && (!a.gzip || weights[best.encoding] >= weights["gzip"]) {
		if f, err := s.Web.Open(best.file); err == nil {
			defer f.Close()
			if unchanged(best.encoding) {
				return
			}
			h.Set("Content-Length", strconv.FormatInt(best.size, 10))
			if r.Method != "HEAD" {
				io.Copy(w, f)
			}
			return
		}
	}
	if weights["gzip"] > 0 && weights["gzip"] >= identity {
		if gz := s.assetGzip(a); gz != nil {
			if unchanged("gzip") {
				return
			}
			h.Set("Content-Length", strconv.Itoa(len(gz)))
			if r.Method != "HEAD" {
				w.Write(gz)
			}
			return
		}
	}
	if forbidIdentity {
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotAcceptable)
		return
	}
	if unchanged("") {
		return
	}
	h.Set("Content-Length", strconv.Itoa(a.size))
	if r.Method == "HEAD" {
		return
	}
	if a.body != nil || a.src == "" {
		w.Write(a.body)
		return
	}
	f, err := s.Web.Open(a.src)
	if err != nil {
		return
	}
	defer f.Close()
	io.Copy(w, f)
}
