package store

import (
	"database/sql"
	"errors"
)

// Playlists: each user's own lists of movies and episodes, played in
// order. A title is in a playlist at most once. Titles in libraries the
// user can't see (any more) stay in the list but are left out of what it
// shows and plays.

const (
	MaxPlaylists     = 200
	MaxPlaylistItems = 5000
)

var (
	ErrPlaylistLimit = errors.New("you have as many playlists as Lex allows; delete one first")
	ErrPlaylistFull  = errors.New("a playlist holds at most 5000 titles")
	ErrNotPlayable   = errors.New("only movies, shows, seasons and episodes can go in a playlist")
)

type Playlist struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
	CoverID   int64  `json:"coverId,omitempty"` // the first title, for artwork
	UpdatedAt int64  `json:"updatedAt"`
}

// playlistCols reads a playlist with what its user may see of it.
const playlistCols = `p.id, p.name, p.updated_at,
	(SELECT COUNT(*) FROM playlist_items pi JOIN items i ON i.id=pi.item_id WHERE pi.playlist_id=p.id AND ` + libAccess + `),
	COALESCE((SELECT pi.item_id FROM playlist_items pi JOIN items i ON i.id=pi.item_id WHERE pi.playlist_id=p.id AND ` + libAccess + ` ORDER BY pi.pos LIMIT 1),0)`

func (s *Store) queryPlaylists(where string, args ...any) ([]*Playlist, error) {
	rows, err := s.db.Query(`SELECT `+playlistCols+` FROM playlists p `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Playlist{}
	for rows.Next() {
		p := &Playlist{}
		if err := rows.Scan(&p.ID, &p.Name, &p.UpdatedAt, &p.Count, &p.CoverID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Playlists lists a user's playlists, most recently changed first.
func (s *Store) Playlists(uid int64) ([]*Playlist, error) {
	return s.queryPlaylists(`WHERE p.user_id=:uid ORDER BY p.updated_at DESC, p.id DESC`, sql.Named("uid", uid))
}

// Playlist returns one of a user's playlists (ErrNotFound for anyone else's).
func (s *Store) Playlist(uid, id int64) (*Playlist, error) {
	ps, err := s.queryPlaylists(`WHERE p.user_id=:uid AND p.id=:id`, sql.Named("uid", uid), sql.Named("id", id))
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	return ps[0], nil
}

// CreatePlaylist makes an empty playlist.
func (s *Store) CreatePlaylist(uid int64, name string) (*Playlist, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM playlists WHERE user_id=?`, uid).Scan(&n); err != nil {
		return nil, err
	}
	if n >= MaxPlaylists {
		return nil, ErrPlaylistLimit
	}
	t := now()
	res, err := s.db.Exec(`INSERT INTO playlists(user_id,name,created_at,updated_at) VALUES(?,?,?,?)`, uid, name, t, t)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.Playlist(uid, id)
}

// owned reports whether playlist id is the user's.
func owned(tx dbtx, uid, id int64) error {
	var one int
	err := tx.QueryRow(`SELECT 1 FROM playlists WHERE id=? AND user_id=?`, id, uid).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *Store) RenamePlaylist(uid, id int64, name string) error {
	res, err := s.db.Exec(`UPDATE playlists SET name=?, updated_at=? WHERE id=? AND user_id=?`, name, now(), id, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeletePlaylist(uid, id int64) error {
	res, err := s.db.Exec(`DELETE FROM playlists WHERE id=? AND user_id=?`, id, uid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PlaylistItems returns the titles of a playlist the user may see, in
// order, with their watch state.
func (s *Store) PlaylistItems(uid, id int64) ([]*Item, error) {
	if err := owned(s.db, uid, id); err != nil {
		return nil, err
	}
	return s.queryItemsUD(udSelectCols(childCols, `WHERE i.id IN (SELECT item_id FROM playlist_items WHERE playlist_id=:pid)
		ORDER BY (SELECT pos FROM playlist_items p WHERE p.playlist_id=:pid AND p.item_id=i.id)`),
		sql.Named("uid", uid), sql.Named("pid", id))
}

// AddToPlaylist appends a movie or episode, or a show's or season's
// episodes in order (specials last), to the end of a playlist. Titles
// already in it stay where they are. It returns how many were added.
func (s *Store) AddToPlaylist(uid, id int64, it *Item) (int, error) {
	var ids []int64
	switch it.Kind {
	case "movie", "episode":
		ids = []int64{it.ID}
	case "show", "season":
		col := "show_id"
		if it.Kind == "season" {
			col = "parent_id"
		}
		rows, err := s.db.Query(`SELECT e.id FROM items e WHERE e.`+col+`=? AND e.kind='episode'
			AND EXISTS (SELECT 1 FROM files f WHERE f.item_id=e.id AND f.extra='')
			ORDER BY e.season=0, e.season, e.episode, e.id`, it.ID)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var e int64
			if err := rows.Scan(&e); err != nil {
				rows.Close()
				return 0, err
			}
			ids = append(ids, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
	default:
		return 0, ErrNotPlayable
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := owned(tx, uid, id); err != nil {
		return 0, err
	}
	var count, last int
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(pos),0) FROM playlist_items WHERE playlist_id=?`, id).Scan(&count, &last); err != nil {
		return 0, err
	}
	added := 0
	for _, item := range ids {
		if count+added >= MaxPlaylistItems {
			return 0, ErrPlaylistFull
		}
		res, err := tx.Exec(`INSERT OR IGNORE INTO playlist_items(playlist_id,item_id,pos) VALUES(?,?,?)`, id, item, last+added+1)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	if _, err := tx.Exec(`UPDATE playlists SET updated_at=? WHERE id=?`, now(), id); err != nil {
		return 0, err
	}
	return added, tx.Commit()
}

// SetPlaylistOrder reorders a playlist and drops what order leaves out.
// order may only name titles already in it. Titles the user can't see
// right now (not in order, since they weren't shown) keep their place
// at the end.
func (s *Store) SetPlaylistOrder(uid, id int64, order []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := owned(tx, uid, id); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT pi.item_id, `+libAccess+` FROM playlist_items pi JOIN items i ON i.id=pi.item_id
		WHERE pi.playlist_id=:pid ORDER BY pi.pos`, sql.Named("uid", uid), sql.Named("pid", id))
	if err != nil {
		return err
	}
	in := map[int64]bool{}
	var hidden []int64
	for rows.Next() {
		var item int64
		var visible bool
		if err := rows.Scan(&item, &visible); err != nil {
			rows.Close()
			return err
		}
		in[item] = true
		if !visible {
			hidden = append(hidden, item)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, item := range order {
		if !in[item] {
			return errors.New("the order names a title that isn't in the playlist")
		}
		if seen[item] {
			return errors.New("the order names a title twice")
		}
		seen[item] = true
	}
	if _, err := tx.Exec(`DELETE FROM playlist_items WHERE playlist_id=?`, id); err != nil {
		return err
	}
	for i, item := range append(order, hidden...) {
		if seen[item] && i >= len(order) {
			continue
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO playlist_items(playlist_id,item_id,pos) VALUES(?,?,?)`, id, item, i+1); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE playlists SET updated_at=? WHERE id=?`, now(), id); err != nil {
		return err
	}
	return tx.Commit()
}
