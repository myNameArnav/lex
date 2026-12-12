package api

import (
	"context"
	"sync"
	"time"

	"lex/internal/arr"
)

// WebhookRescan is how often the periodic rescan runs at most while every
// configured Sonarr/Radarr calls Lex's rescan webhook: they report their
// imports, so frequent scans only find nothing and wake the hard drive
// (48 empty scans a day at the 30-minute default). The long scan still
// catches files added by hand.
const WebhookRescan = 6 * time.Hour

// webhookCheckEvery is how long a check of the apps' webhooks is trusted.
const webhookCheckEvery = 6 * time.Hour

var webhookState struct {
	sync.Mutex
	key     string // the settings the result is for
	checked time.Time
	ok      bool
}

// ArrWebhooksConnected reports whether Sonarr and/or Radarr are set up
// (address and API key saved) and every one of them calls Lex's rescan
// webhook with the current token. Asked of the apps at most every few
// hours; an app that can't be reached counts as not connected.
func (s *Server) ArrWebhooksConnected(ctx context.Context) bool {
	cfg := s.St.Config()
	var apps []*arr.Client
	for _, a := range [][2]string{{cfg.RadarrURL, cfg.RadarrKey}, {cfg.SonarrURL, cfg.SonarrKey}} {
		if a[0] != "" && a[1] != "" {
			apps = append(apps, &arr.Client{Base: a[0], Key: a[1]})
		}
	}
	if len(apps) == 0 {
		return false
	}
	key := cfg.RadarrURL + "\x00" + cfg.RadarrKey + "\x00" + cfg.SonarrURL + "\x00" + cfg.SonarrKey + "\x00" + cfg.WebhookToken
	webhookState.Lock()
	defer webhookState.Unlock()
	if webhookState.key == key && time.Since(webhookState.checked) < webhookCheckEvery {
		return webhookState.ok
	}
	ok := true
	for _, c := range apps {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err := c.Check(cctx, s.webhookPath())
		cancel()
		if err != nil || !st.Connected {
			ok = false
			break
		}
	}
	if ok != webhookState.ok || webhookState.key != key {
		if ok {
			s.Log.Infof("scan: Sonarr/Radarr call the rescan webhook; periodic rescans run at most every %s", WebhookRescan)
		} else if webhookState.ok {
			s.Log.Infof("scan: Sonarr/Radarr webhook not connected; periodic rescans follow the setting again")
		}
	}
	webhookState.key, webhookState.checked, webhookState.ok = key, time.Now(), ok
	return ok
}
