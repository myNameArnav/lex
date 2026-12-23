package api

import (
	"strings"
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/store"
)

// A TV played on before stays in the list while it is asleep, can be played on
// from there, and isn't listed twice.
func TestSeenScreen(t *testing.T) {
	s, h, token, itemID, tv := screenServer(t, fcast4)
	found := s.screens.found[0]
	seen := store.SeenScreen{AddedScreen: store.AddedScreen{ID: "old", Name: "Bedroom", Addr: tv.Addr, Key: tv.Key}, MAC: "02:00:00:00:00:01"}
	if err := s.St.SawScreen(seen); err != nil {
		t.Fatal(err)
	}
	// Under another name, it has the same key.
	if l := s.findScreens(false); len(l) != 1 || l[0].ID != "tv1" || l[0].MAC != seen.MAC {
		t.Fatalf("awake: %+v", l)
	}
	seen.ID, seen.Name = found.ID, found.Name
	if err := s.St.SawScreen(seen); err != nil {
		t.Fatal(err)
	}
	if l := s.St.SeenScreens(); len(l) != 1 || l[0].ID != "tv1" {
		t.Fatalf("seen: %+v", l)
	}
	s.screens.found, s.screens.foundAt = []screens.Device{{ID: "other", Name: "Other", Kind: screens.Cast, Addr: "127.0.0.1:1"}}, time.Now()
	w := adminRequest(t, h, token, "GET", "/api/screens", "")
	if !strings.Contains(w.Body.String(), `"Den"`) || strings.Contains(w.Body.String(), "02:00") {
		t.Fatalf("asleep: %s", w.Body)
	}
	if w := adminRequest(t, h, token, "POST", "/api/screens/tv1/play", playBody(itemID, "")); w.Code != 200 {
		t.Fatalf("play: %d %s", w.Code, w.Body)
	}
	eventually(t, "playing", func() bool { v, _ := playingNow(t, h, token); return v.State == "playing" })

	// One added by address is only listed as long as it is added.
	if err := s.St.SawScreen(store.SeenScreen{AddedScreen: store.AddedScreen{ID: "gone", Name: "Gone", Key: "k"}, Added: true, MAC: seen.MAC}); err != nil {
		t.Fatal(err)
	}
	if w := adminRequest(t, h, token, "GET", "/api/screens", ""); strings.Contains(w.Body.String(), "Gone") {
		t.Errorf("removed: %s", w.Body)
	}
}
