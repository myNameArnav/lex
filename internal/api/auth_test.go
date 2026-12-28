package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMeReportsCaps(t *testing.T) {
	s, h := securityServer(t)
	admin, err := s.St.CreateInitialAdmin("admin", "test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := s.St.CreateUser("viewer", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, _ := s.St.CreateToken(admin.ID, "Test", "127.0.0.1")
	viewerToken, _ := s.St.CreateToken(viewer.ID, "Test", "127.0.0.1")

	caps := func(t *testing.T, token string) map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "http://lex.test/api/me", nil)
		r.AddCookie(&http.Cookie{Name: "lex_token", Value: token})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("GET /api/me: %d %s", w.Code, w.Body.String())
		}
		var body struct{ Caps map[string]any }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Caps
	}
	want := func(t *testing.T, got map[string]any, subs, cache, live bool) {
		t.Helper()
		// The quality menu labels resolutions from the server's transcode cap.
		if v, ok := got["transcode"].(bool); !ok || v != s.St.Config().EnableTranscode {
			t.Errorf("transcode = %v, want %v", got["transcode"], s.St.Config().EnableTranscode)
		}
		if v, ok := got["maxTranscodeHeight"].(float64); !ok || int(v) != s.St.Config().MaxTranscodeHeight || v <= 0 {
			t.Errorf("maxTranscodeHeight = %v, want %d", got["maxTranscodeHeight"], s.St.Config().MaxTranscodeHeight)
		}
		if v, ok := got["liveTv"]; !ok || v != live {
			t.Errorf("liveTv = %v (present %v), want %v", v, ok, live)
		}
		if v, ok := got["subtitleSearch"]; !ok || v != subs {
			t.Errorf("subtitleSearch = %v (present %v), want %v", v, ok, subs)
		}
		if v, ok := got["cacheEnabled"]; !ok || v != cache {
			t.Errorf("cacheEnabled = %v (present %v), want %v", v, ok, cache)
		}
	}

	want(t, caps(t, adminToken), false, false, false)
	want(t, caps(t, viewerToken), false, false, false)

	cfg := s.St.Config()
	cfg.OpenSubtitlesKey = "  key  "
	cfg.CacheEnabled = true
	cfg.LiveTV = true
	if _, err := s.St.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	want(t, caps(t, adminToken), true, true, true)
	// The cache actions are admin-only, so viewers never see it enabled;
	// Live TV is for everyone.
	want(t, caps(t, viewerToken), true, false, true)

	cfg.OpenSubtitlesKey = "   "
	if _, err := s.St.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	want(t, caps(t, adminToken), false, true, true)

	// Signing in returns the caps too, so the UI needn't ask again.
	r := httptest.NewRequest("POST", "http://lex.test/api/auth/login", strings.NewReader(`{"name":"viewer","password":"test-password-123"}`))
	r.Header.Set("Origin", "http://lex.test")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	var login struct{ Caps map[string]any }
	if err := json.Unmarshal(w.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	want(t, login.Caps, false, false, true)
}
func TestClientName(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36":                    "Chrome on macOS",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Ladybird/2026.47.7 AppleWebKit/537.36 (KHTML, like Gecko) Chrome/153.0.0.0 Safari/537.36": "Ladybird on macOS",
		"Mozilla/5.0 (X11; Linux x86_64) Ladybird/2026.47.7 AppleWebKit/537.36 (KHTML, like Gecko) Chrome/153.0.0.0 Safari/537.36":                 "Ladybird on Linux",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:145.0) Gecko/20100101 Firefox/145.0":                                                     "Firefox on macOS",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Edg/142.0.0.0":            "Edge on Windows",
		"Lex/0.1.8 (Android 14; Pixel 8)":       "Lex on Pixel 8",
		"Lex/0.1.8 (Android 9; HiSmartTV A4)":   "Lex on HiSmartTV A4",
		"Lex/0.1.8 (Android 13; Tab (2nd gen))": "Lex on Tab (2nd gen)",
		"Lex/0.1.8 (Android 14; )":              "Lex on Android",
	} {
		if got := clientName(ua); got != want {
			t.Errorf("clientName(%q) = %q, want %q", ua, got, want)
		}
	}
}

func TestPatchAccountPrefs(t *testing.T) {
	f := newAccessFixture(t)
	patch := func(token, changes string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"userId": f.kidID, "changes": json.RawMessage(changes)})
		if code, resp := f.do(t, token, "PATCH", "/api/me/prefs", string(body)); code != want {
			t.Fatalf("PATCH: %d %s, want %d", code, resp, want)
		}
	}
	patch(f.kid, `{"audioLang":"jpn","skipBack":15}`, 200)
	patch(f.kid, `{"autoplayNext":false,"skipBack":null}`, 200)
	patch(f.admin, `{"audioLang":"eng"}`, 409)
	patch(f.kid, `[]`, 400)
	patch(f.kid, `{"x":"`+strings.Repeat("x", 65520)+`"}`, 400)
	var me struct{ Prefs map[string]any }
	f.getJSON(t, f.kid, "/api/me", &me)
	if len(me.Prefs) != 2 || me.Prefs["audioLang"] != "jpn" || me.Prefs["autoplayNext"] != false {
		t.Errorf("unexpected prefs: %+v", me.Prefs)
	}
}
