package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// fakeArr is a Sonarr/Radarr whose webhook list points at url.
func fakeArr(t *testing.T, url *atomic.Value, calls *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/v3/system/status":
			json.NewEncoder(w).Encode(map[string]string{"appName": "Sonarr", "version": "4"})
		case "/api/v3/notification":
			json.NewEncoder(w).Encode([]map[string]any{{"implementation": "Webhook",
				"fields": []map[string]any{{"name": "url", "value": url.Load().(string)}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The long rescan interval applies only while every configured app calls
// the webhook with the current token, and the apps are asked once per
// check period, not every minute.
func TestArrWebhooksConnected(t *testing.T) {
	s, _ := securityServer(t)
	resetWebhookState := func() {
		webhookState.Lock()
		webhookState.key, webhookState.ok = "", false
		webhookState.Unlock()
	}
	resetWebhookState()
	t.Cleanup(resetWebhookState)
	if s.ArrWebhooksConnected(t.Context()) {
		t.Fatal("connected with no apps configured")
	}
	var url atomic.Value
	var calls atomic.Int32
	app := fakeArr(t, &url, &calls)
	cfg := s.St.Config()
	cfg.SonarrURL, cfg.SonarrKey, cfg.RadarrURL, cfg.RadarrKey = app.URL, "k", "", ""
	s.St.SaveConfig(cfg)
	url.Store("http://lex:8080" + s.webhookPath())
	if !s.ArrWebhooksConnected(t.Context()) {
		t.Fatal("not connected")
	}
	n := calls.Load()
	s.ArrWebhooksConnected(t.Context())
	if calls.Load() != n {
		t.Fatal("asked the app again within the check period")
	}
	// A new token (or other settings) checks again: the old webhook would
	// be refused.
	cfg = s.St.Config()
	cfg.WebhookToken = "rotated"
	s.St.SaveConfig(cfg)
	if s.ArrWebhooksConnected(t.Context()) {
		t.Fatal("connected with a stale token")
	}
	// Radarr configured too but unreachable: not every app reports imports.
	url.Store("http://lex:8080" + s.webhookPath())
	cfg = s.St.Config()
	cfg.RadarrURL, cfg.RadarrKey = "http://127.0.0.1:1", "k"
	s.St.SaveConfig(cfg)
	if s.ArrWebhooksConnected(t.Context()) {
		t.Fatal("connected while Radarr can't be reached")
	}
}
