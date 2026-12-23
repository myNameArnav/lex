package api

import (
	"errors"
	"net/http"

	"lex/internal/screens"
	"lex/internal/store"
)

// identifyScreen is replaced by tests, whose TVs are on this machine.
var identifyScreen = func(address string) (screens.Device, error) {
	addr, err := screens.Address(address)
	if err != nil {
		return screens.Device{}, err
	}
	return screens.Identify(addr)
}

func (s *Server) addedScreens() []screens.Device {
	var out []screens.Device
	for _, a := range s.St.AddedScreens() {
		out = append(out, screens.Device{ID: a.ID, Name: a.Name, Kind: screens.FCast, Addr: a.Addr, Key: a.Key, Added: true})
	}
	return out
}

// addScreen adds a TV that the search doesn't find, by address. Adding it
// again takes over its new name and key.
func (s *Server) addScreen(w http.ResponseWriter, r *http.Request) {
	if !s.screensAllowed(w, r) {
		return
	}
	var req struct {
		Address string `json:"address"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	d, err := identifyScreen(req.Address)
	switch {
	case errors.Is(err, screens.ErrAddress):
		writeErr(w, 400, err.Error())
		return
	case errors.Is(err, screens.ErrNotAllowed):
		writeErr(w, 502, "that TV has blocked Lex. Allow it in the player's settings on the TV")
		return
	case err != nil:
		s.Log.Infof("tv: adding one by address: %v", err)
		writeErr(w, 502, "no FCast v4 player answered there. Is the TV on, with its player running?")
		return
	}
	if err := s.St.AddScreen(store.AddedScreen{ID: d.ID, Name: d.Name, Addr: d.Addr, Key: d.Key}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, d)
}

func (s *Server) removeScreen(w http.ResponseWriter, r *http.Request) {
	if err := s.St.RemoveScreen(r.PathValue("id")); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
