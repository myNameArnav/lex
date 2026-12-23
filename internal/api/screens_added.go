package api

import (
	"errors"
	"net/http"
	"slices"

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

// sawScreen remembers a TV with an FCast player that accepted a connection.
// Cast devices aren't kept: this is only tried with FCast.
func (s *Server) sawScreen(d screens.Device) {
	if d.Kind != screens.FCast {
		return
	}
	if mac := screens.MAC(d.Addr); mac != "" {
		d.MAC = mac
	}
	if d.MAC == "" {
		return // it couldn't be woken up
	}
	if err := s.St.SawScreen(store.SeenScreen{AddedScreen: store.AddedScreen{ID: d.ID, Name: d.Name, Addr: d.Addr, Key: d.Key}, Added: d.Added, MAC: d.MAC}); err != nil {
		s.Log.Warnf("tv: remembering %s: %v", d.Name, err)
	}
}

// withSeen gives the TVs in list their hardware address, and adds those that
// were played on before but didn't answer now.
func (s *Server) withSeen(list []screens.Device) []screens.Device {
	var asleep []screens.Device
	for _, a := range s.St.SeenScreens() {
		if i := slices.IndexFunc(list, func(d screens.Device) bool { return d.ID == a.ID || (d.Key != "" && d.Key == a.Key) }); i >= 0 {
			list[i].MAC = a.MAC
		} else if !a.Added {
			asleep = append(asleep, screens.Device{ID: a.ID, Name: a.Name, Kind: screens.FCast, Addr: a.Addr, Key: a.Key, MAC: a.MAC})
		}
	}
	return screens.Merge(list, asleep)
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
