package api

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/store"
	"lex/internal/stream"
)

func (s *Server) publicInfo(w http.ResponseWriter, r *http.Request) {
	n, _ := s.St.UserCount()
	writeJSON(w, map[string]any{
		"serverName":    s.St.Config().ServerName,
		"version":       s.Version,
		"setupRequired": n == 0,
	})
}

func (s *Server) issueToken(w http.ResponseWriter, r *http.Request, u *store.User) {
	ip := s.clientIP(r)
	tok, err := s.St.CreateToken(u.ID, clientName(r.UserAgent()), ip)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: "lex_token", Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.isHTTPS(r), Expires: time.Now().Add(365 * 24 * time.Hour),
	})
	writeJSON(w, map[string]any{"user": u, "token": tok, "caps": s.caps(u), "prefs": userPrefs(u)})
}

// caps tells the UI which optional features are usable, so it can hide
// actions that would only fail: subtitle search needs an OpenSubtitles key
// (and, when admins limit it, an admin),
// the SSD cache actions are admin-only and need the cache enabled, and Live
// TV is off unless an admin turns it on. maxTranscodeHeight is the
// server's cap on transcoded video, so the quality menu can say which
// resolution each bitrate will actually be delivered at.
// serverCaps tells the UI which optional features this user can use.
type serverCaps struct {
	SubtitleSearch     bool `json:"subtitleSearch"`
	CacheEnabled       bool `json:"cacheEnabled"`
	LiveTV             bool `json:"liveTv"`
	MaxTranscodeHeight int  `json:"maxTranscodeHeight"`
	// The player suggests a lower quality only when the server can make one.
	Transcode bool `json:"transcode"`
	// CastProfiles are the Cast device types a viewer can pick from.
	CastProfiles []castProfileView `json:"castProfiles"`
	PlayOnTV     bool              `json:"playOnTv"`
	// Offline: the server takes what an app watched without a connection
	// (offline.go), so the app can offer downloads.
	Offline bool `json:"offline"`
}

type castProfileView struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Note  string `json:"note"`
}

func (s *Server) caps(u *store.User) serverCaps {
	c := s.St.Config()
	return serverCaps{
		SubtitleSearch:     strings.TrimSpace(c.OpenSubtitlesKey) != "" && subsAllowed(c, u),
		CacheEnabled:       u.IsAdmin && c.CacheEnabled,
		LiveTV:             c.LiveTV,
		MaxTranscodeHeight: c.MaxTranscodeHeight,
		Transcode:          c.EnableTranscode,
		CastProfiles:       castProfileViews(),
		PlayOnTV:           s.mayPlayOnTV(u),
		Offline:            true,
	}
}

func castProfileViews() []castProfileView {
	out := make([]castProfileView, len(stream.CastProfiles))
	for i, p := range stream.CastProfiles {
		out[i] = castProfileView{Key: p.Key, Label: p.Label, Note: p.Note}
	}
	return out
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	n, err := s.St.UserCount()
	if err != nil {
		writeErr(w, 503, "setup isn't available right now; try again in a moment")
		return
	}
	if n > 0 {
		writeErr(w, 409, store.ErrSetupCompleted.Error())
		return
	}
	var req struct{ Name, Password string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u, err := s.St.CreateInitialAdmin(req.Name, req.Password)
	if errors.Is(err, store.ErrSetupCompleted) {
		writeErr(w, 409, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.Log.Infof("setup: created admin %q", u.Name)
	s.issueToken(w, r, u)
}

// Failed sign-ins are counted per client address and, with a higher
// threshold, per username, so guesses spread over many addresses are still
// slowed. Keys starting with "name:" are usernames.
const (
	loginWindow       = 10 * time.Minute
	loginLimit        = 10
	accountLoginLimit = 20
)

func loginKeyLimit(key string) int {
	if strings.HasPrefix(key, "name:") {
		return accountLoginLimit
	}
	return loginLimit
}

// loginNameKey case-folds a username the way the users.name column compares.
func loginNameKey(name string) string {
	return "name:" + strings.ToLower(strings.TrimSpace(name))
}

func (s *Server) loginAllowed(key string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	return s.loginAllowedLocked(key)
}

func (s *Server) loginAllowedLocked(key string) bool {
	f := s.loginFail[key]
	return f == nil || time.Since(f.start) > loginWindow || f.n < loginKeyLimit(key)
}

// loginAttempt counts a sign-in for these keys before its password is
// checked, so guesses sent at once can't all pass the limit; a right
// password takes it back (loginCleared, loginUncount). ok is false, with
// nothing counted, when any key is at its limit. reached reports whether
// this one brought the last key to it.
func (s *Server) loginAttempt(keys ...string) (ok, reached bool) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	for _, k := range keys {
		if !s.loginAllowedLocked(k) {
			return false, false
		}
	}
	for _, k := range keys {
		reached = s.countLoginLocked(k)
	}
	return true, reached
}

// loginUncount takes back one attempt that turned out right.
func (s *Server) loginUncount(keys ...string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	for _, k := range keys {
		if f := s.loginFail[k]; f != nil {
			if f.n--; f.n <= 0 {
				delete(s.loginFail, k)
			}
		}
	}
}

// loginCleared forgets failures for these keys after a successful sign-in.
func (s *Server) loginCleared(keys ...string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	for _, k := range keys {
		delete(s.loginFail, k)
	}
}

// countLoginLocked counts an attempt and reports whether it just reached the
// limit (loginMu held).
func (s *Server) countLoginLocked(key string) bool {
	f := s.loginFail[key]
	if f == nil || time.Since(f.start) > loginWindow {
		f = &failWindow{start: time.Now()}
		s.loginFail[key] = f
	}
	f.n++
	reached := f.n == loginKeyLimit(key)
	// Keep the map bounded.
	if len(s.loginFail) > 1000 {
		for k, v := range s.loginFail {
			if time.Since(v.start) > loginWindow {
				delete(s.loginFail, k)
			}
		}
		// Attackers can send many different IPs through a trusted proxy.
		// Evict the oldest window even if every entry is still live.
		if len(s.loginFail) > 1000 {
			var oldest string
			var started time.Time
			for k, v := range s.loginFail {
				if oldest == "" || v.start.Before(started) {
					oldest, started = k, v.start
				}
			}
			delete(s.loginFail, oldest)
		}
	}
	return reached
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.loginAllowed(ip) {
		writeErr(w, 429, "too many failed attempts; try again in a few minutes")
		return
	}
	var req struct{ Name, Password string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	// Unknown names are counted too, so the response never reveals which exist.
	account := loginNameKey(req.Name)
	ok, last := s.loginAttempt(ip, account)
	if !ok {
		writeErr(w, 429, "too many failed attempts; try again in a few minutes")
		return
	}
	u, err := s.St.Authenticate(req.Name, req.Password)
	if err != nil {
		if last {
			s.Log.Warnf("sign-in for %q paused for %s after %d failed attempts", req.Name, loginWindow, accountLoginLimit)
		}
		s.Log.Warnf("failed login for %q from %s", req.Name, ip)
		writeErr(w, 401, "invalid username or password")
		return
	}
	s.loginCleared(ip, account)
	s.Log.Infof("login: %s from %s", u.Name, ip)
	s.issueToken(w, r, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if t := s.token(r); t != "" {
		s.St.DeleteToken(t)
	}
	http.SetCookie(w, &http.Cookie{Name: "lex_token", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, map[string]bool{"ok": true})
}

func userPrefs(u *store.User) json.RawMessage {
	if u.Prefs == "" {
		return json.RawMessage("{}")
	}
	return json.RawMessage(u.Prefs)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	prefs := userPrefs(u)
	cfg := s.St.Config()
	addresses, _ := store.ServerAddresses(cfg.Addresses) // checked when saved
	writeJSON(w, map[string]any{"user": u, "prefs": prefs, "serverName": cfg.ServerName, "version": s.Version, "serverId": s.St.ServerID(), "caps": s.caps(u),
		// What an app needs to reach this same server elsewhere too (package identity).
		"key": s.Identity.Fingerprint(), "addresses": nonNil(addresses)})
}

// proof lets an app check that this is the server it signed in to, before
// it sends its token here. Anyone may ask: the answer only says that the
// server has its key, and a nonce that wasn't made up just now proves nothing.
func (s *Server) proof(w http.ResponseWriter, r *http.Request) {
	if !s.proofs.allow(s.clientIP(r)) {
		writeErr(w, 429, "too many requests; try again in a minute")
		return
	}
	nonce, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("nonce"))
	if err != nil || len(nonce) < 16 || len(nonce) > 64 {
		writeErr(w, 400, "the nonce must be 16 to 64 bytes in base64url")
		return
	}
	p, err := s.Identity.Prove(nonce)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, p)
}

// proofsPerMinute is far more than an app needs, which asks once for every
// https address when it looks for the server.
const proofsPerMinute = 60

// proofLimit counts proofs by client address, so that nobody can keep the
// server busy signing.
type proofLimit struct {
	mu    sync.Mutex
	since time.Time
	asked map[string]int
}

func (l *proofLimit) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.asked == nil || time.Since(l.since) > time.Minute || len(l.asked) > 10000 {
		l.since, l.asked = time.Now(), map[string]int{}
	}
	l.asked[ip]++
	return l.asked[ip] <= proofsPerMinute
}

func (s *Server) savePrefs(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := readJSON(r, &raw); err != nil || len(raw) > 64<<10 {
		writeErr(w, 400, "bad prefs")
		return
	}
	if err := s.St.SetPrefs(userOf(r).ID, string(raw)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct{ Current, New string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u := userOf(r)
	// Share the login limiter so a stolen session can't brute-force the
	// current password. Keyed per account as well as per address.
	ip, account := s.clientIP(r), "user:"+strconv.FormatInt(u.ID, 10)
	if ok, _ := s.loginAttempt(ip, account); !ok {
		writeErr(w, 429, "too many failed attempts; try again in a few minutes")
		return
	}
	if _, err := s.St.Authenticate(u.Name, req.Current); err != nil {
		s.Log.Warnf("failed password change for %q from %s", u.Name, ip)
		writeErr(w, 403, "current password is incorrect")
		return
	}
	s.loginUncount(ip, account)
	if err := s.St.SetPassword(u.ID, req.New); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// SetPassword revoked all tokens; sign this device back in.
	s.issueToken(w, r, u)
}

// webhookScan lets Sonarr/Radarr (Connect → Webhook) trigger a rescan.
func (s *Server) webhookScan(w http.ResponseWriter, r *http.Request) {
	want := s.St.Config().WebhookToken
	got := r.URL.Query().Get("token")
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		writeErr(w, 403, "bad token")
		return
	}
	// Sonarr/Radarr's Test button (and Lex's own Connect) send a Test
	// event: answer it without starting a scan.
	var ev scanEvent
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&ev); err != nil {
		ev = scanEvent{}
	}
	if ev.EventType == "Test" {
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	s.Log.Infof("webhook: scan requested from %s", s.clientIP(r))
	id, folder := s.importScope(ev)
	s.Scanner.TriggerFolder(id, folder)
	writeJSON(w, map[string]bool{"ok": true})
}

// lexApp is how Lex's own Android app names itself, with the device's model.
var lexApp = regexp.MustCompile(`^Lex/\S+ \(Android[^;]*;([ -~]*)\)$`)

// clientName makes a short "Browser on OS" label from a user agent, or
// "Lex on Pixel 8" for the Android app.
func clientName(ua string) string {
	if m := lexApp.FindStringSubmatch(ua); m != nil {
		model := strings.TrimSpace(m[1])
		if model == "" {
			model = "Android"
		}
		return "Lex on " + model[:min(len(model), 60)]
	}
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Ladybird/"):
		// Ladybird's user agent also carries Chrome/ and Safari/ tokens.
		browser = "Ladybird"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	case strings.HasPrefix(ua, "lex-cli/"):
		browser = "Lex command line"
	case strings.Contains(ua, "curl/"):
		browser = "curl"
	case strings.Contains(ua, "mpv"):
		// "libmpv" (mpv-android) or "mpv <version>".
		browser = "mpv"
	case strings.Contains(ua, "VLC/"):
		browser = "VLC" // VLC/3.0.x LibVLC/3.0.x
	case strings.Contains(ua, "Lavf/"):
		browser = "Media player" // other FFmpeg-based players
	}
	osName := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		osName = "iPhone"
	case strings.Contains(ua, "iPad"):
		osName = "iPad"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "Mac OS X"):
		osName = "macOS"
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "CrOS"):
		osName = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	if strings.Contains(ua, "SMART-TV") || strings.Contains(ua, "Tizen") || strings.Contains(ua, "Web0S") {
		osName = "TV"
	}
	if osName == "" {
		return browser
	}
	return browser + " on " + osName
}

// patchPrefs changes just the keys edited on this device. The account
// can have changed in another tab since the settings page was opened.
func (s *Server) patchPrefs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID  int64           `json:"userId"`
		Changes json.RawMessage `json:"changes"`
	}
	if err := readJSON(r, &req); err != nil || len(req.Changes) == 0 || req.Changes[0] != '{' || len(req.Changes) > 64<<10 {
		writeErr(w, 400, "bad prefs")
		return
	}
	id := userOf(r).ID
	if req.UserID != id {
		writeErr(w, 409, "account changed")
		return
	}
	ok, err := s.St.PatchPrefs(id, string(req.Changes))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if !ok {
		writeErr(w, 400, "prefs too large")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
