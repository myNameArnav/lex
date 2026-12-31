package api

import (
	"net/http"
	"sync"

	"golang.org/x/mod/semver"
	"lex/internal/version"
)

// Updates keeps network checks explicit. Only the exact release returned by
// the last check may be handed to the host's updater.
type Updates struct {
	Latest          func() (string, error)
	Mode            func() string
	Install         func(string) error
	mu              sync.Mutex
	latest          string
	running, failed bool
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	u := &s.Updates
	mode := "manual"
	if u.Mode != nil {
		mode = u.Mode()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	current := "v" + version.Release()
	writeJSON(w, map[string]any{"current": current, "latest": u.latest, "available": semver.Compare(u.latest, current) > 0, "mode": mode, "running": u.running, "failed": u.failed})
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	u := &s.Updates
	if u.Latest == nil {
		writeErr(w, 503, "This server can’t check for updates")
		return
	}
	tag, err := u.Latest()
	if err != nil {
		writeErr(w, 502, "Couldn’t check GitHub releases. Try again later.")
		return
	}
	u.mu.Lock()
	if !u.running {
		u.latest = tag
		u.failed = false
	}
	u.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) installUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tag string `json:"tag"`
	}
	if readJSON(r, &req) != nil {
		writeErr(w, 400, "Expected a release tag")
		return
	}
	u := &s.Updates
	u.mu.Lock()
	defer u.mu.Unlock()
	select {
	case <-s.Restart:
		writeErr(w, 409, "The server is restarting.")
		return
	default:
	}
	if u.running || req.Tag != u.latest || semver.Compare(req.Tag, "v"+version.Release()) <= 0 {
		writeErr(w, 409, "Check for updates again before installing.")
		return
	}
	if u.Mode == nil || u.Mode() != "enabled" || u.Install == nil {
		writeErr(w, 409, "This server can’t be updated from the browser.")
		return
	}
	u.running = true
	u.failed = false
	go func() {
		// On success systemd replaces this process. A return while the old
		// server is still alive means the updater could not complete.
		err := u.Install(req.Tag)
		u.mu.Lock()
		u.running = false
		u.failed = true
		u.mu.Unlock()
		s.Log.Warnf("server update did not finish: %v", err)
	}()
	writeJSON(w, map[string]bool{"ok": true})
}
