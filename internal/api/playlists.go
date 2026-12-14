package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"lex/internal/store"
)

// Playlists: each user's own ordered lists of movies and episodes
// (store/playlists.go). Nobody else, admins included, sees them.

const maxPlaylistName = 100

// playlistName checks a playlist name from a request.
func playlistName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("name the playlist")
	}
	if utf8.RuneCountInString(name) > maxPlaylistName {
		return "", errors.New("playlist names are at most 100 characters")
	}
	return name, nil
}

// playlistErr answers a store error from a playlist call.
func playlistErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrPlaylistLimit), errors.Is(err, store.ErrPlaylistFull), errors.Is(err, store.ErrNotPlayable):
		writeErr(w, 400, err.Error())
	default:
		notFoundOr500(w, err)
	}
}

func (s *Server) listPlaylists(w http.ResponseWriter, r *http.Request) {
	ps, err := s.St.Playlists(userOf(r).ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]any{"playlists": ps})
}

// createPlaylist makes a playlist, with a first title when itemId is set.
func (s *Server) createPlaylist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		ItemID int64  `json:"itemId,omitempty"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	name, err := playlistName(req.Name)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var it *store.Item
	if req.ItemID != 0 {
		var ok bool
		if it, ok = s.itemFor(w, r, req.ItemID); !ok {
			return
		}
	}
	uid := userOf(r).ID
	p, err := s.St.CreatePlaylist(uid, name)
	if err != nil {
		playlistErr(w, err)
		return
	}
	added := 0
	if it != nil {
		if added, err = s.St.AddToPlaylist(uid, p.ID, it); err != nil {
			s.St.DeletePlaylist(uid, p.ID)
			playlistErr(w, err)
			return
		}
		if p, err = s.St.Playlist(uid, p.ID); err != nil {
			notFoundOr500(w, err)
			return
		}
	}
	writeJSON(w, map[string]any{"playlist": p, "added": added})
}

// playlist returns a playlist and the titles in it the user may see.
func (s *Server) playlist(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	uid := userOf(r).ID
	p, err := s.St.Playlist(uid, id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	items, err := s.St.PlaylistItems(uid, id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]any{"playlist": p, "items": nonNilItems(items)})
}

// updatePlaylist renames a playlist and/or sets its order (the titles it
// leaves out are removed).
func (s *Server) updatePlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req struct {
		Name    *string  `json:"name,omitempty"`
		ItemIDs *[]int64 `json:"itemIds,omitempty"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	uid := userOf(r).ID
	if req.Name != nil {
		name, err := playlistName(*req.Name)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if err := s.St.RenamePlaylist(uid, id, name); err != nil {
			notFoundOr500(w, err)
			return
		}
	}
	if req.ItemIDs != nil {
		if err := s.St.SetPlaylistOrder(uid, id, *req.ItemIDs); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				notFoundOr500(w, err)
			} else {
				writeErr(w, 400, err.Error())
			}
			return
		}
	}
	p, err := s.St.Playlist(uid, id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]any{"playlist": p})
}

func (s *Server) deletePlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := s.St.DeletePlaylist(userOf(r).ID, id); err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// addToPlaylist appends a title (a show or season: its episodes).
func (s *Server) addToPlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req struct {
		ItemID int64 `json:"itemId"`
	}
	if err := readJSON(r, &req); err != nil || req.ItemID == 0 {
		writeErr(w, 400, "itemId required")
		return
	}
	it, ok := s.itemFor(w, r, req.ItemID)
	if !ok {
		return
	}
	uid := userOf(r).ID
	added, err := s.St.AddToPlaylist(uid, id, it)
	if err != nil {
		playlistErr(w, err)
		return
	}
	p, err := s.St.Playlist(uid, id)
	if err != nil {
		notFoundOr500(w, err)
		return
	}
	writeJSON(w, map[string]any{"playlist": p, "added": added})
}
