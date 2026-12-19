package store

import (
	"database/sql"
	"errors"
)

// GuideEpisode is one regular episode in a show's episode guide: the full
// list its metadata provider has, aired or not, on disk or not.
type GuideEpisode struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Title   string `json:"title"`
	AirDate string `json:"airDate,omitempty"` // YYYY-MM-DD, empty when not announced
}

// GuideState is when a matched show's guide was last fetched, and from
// which match; FetchedAt is 0 when it has none.
type GuideState struct {
	ShowID      int64
	ProviderIDs map[string]string
	Source      string // the match the guide came from ("tmdb:1399")
	FetchedAt   int64
	LastAir     string // the latest air date in it
}

// GuideSource names a show's match the way show_guides records it:
// "tmdb:1399", or "" when it isn't matched to a provider with a guide.
func GuideSource(providerIDs map[string]string) string {
	src := providerIDs["source"]
	if (src != "tmdb" && src != "tvmaze") || providerIDs[src] == "" {
		return ""
	}
	return src + ":" + providerIDs[src]
}

// SetShowGuide replaces a show's episode guide.
func (s *Store) SetShowGuide(showID int64, source string, eps []GuideEpisode) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	last := ""
	for _, e := range eps {
		last = max(last, e.AirDate)
	}
	// The episodes go with the old guide row (ON DELETE CASCADE).
	if _, err := tx.Exec(`DELETE FROM show_guides WHERE show_id=?`, showID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO show_guides(show_id,source,fetched_at,last_air) VALUES(?,?,?,?)`, showID, source, now(), last); err != nil {
		return err
	}
	ins, err := tx.Prepare(`INSERT OR REPLACE INTO show_episodes(show_id,season,episode,title,air_date) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for _, e := range eps {
		if e.Season <= 0 || e.Episode <= 0 {
			continue // specials aren't part of the guide
		}
		if _, err := ins.Exec(showID, e.Season, e.Episode, e.Title, e.AirDate); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ShowGuide returns a show's episode guide in episode order, if it has one
// from the given match.
func (s *Store) ShowGuide(showID int64, source string) ([]GuideEpisode, bool, error) {
	var have string
	err := s.db.QueryRow(`SELECT source FROM show_guides WHERE show_id=?`, showID).Scan(&have)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (source == "" || have != source) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := s.db.Query(`SELECT season,episode,title,air_date FROM show_episodes WHERE show_id=? ORDER BY season,episode`, showID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []GuideEpisode{}
	for rows.Next() {
		var e GuideEpisode
		if err := rows.Scan(&e.Season, &e.Episode, &e.Title, &e.AirDate); err != nil {
			return nil, false, err
		}
		out = append(out, e)
	}
	return out, true, rows.Err()
}

// GuideStates lists every matched show with when its guide was fetched.
func (s *Store) GuideStates() ([]GuideState, error) {
	rows, err := s.db.Query(`SELECT i.id, i.provider_ids, COALESCE(g.source,''), COALESCE(g.fetched_at,0), COALESCE(g.last_air,'')
		FROM items i LEFT JOIN show_guides g ON g.show_id=i.id
		WHERE i.kind='show' AND i.meta_status=? ORDER BY COALESCE(g.fetched_at,0), i.id`, MetaMatched)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GuideState
	for rows.Next() {
		var g GuideState
		var pids string
		if err := rows.Scan(&g.ShowID, &pids, &g.Source, &g.FetchedAt, &g.LastAir); err != nil {
			return nil, err
		}
		jsonInto(pids, &g.ProviderIDs)
		out = append(out, g)
	}
	return out, rows.Err()
}

// MissingEpisodes returns the episodes in a show's guide that aren't in the
// library, in episode order. ok is false when the show has no guide from its
// current match. An episode file spanning several (S01E01-E02) covers them all.
func (s *Store) MissingEpisodes(show *Item) (missing []GuideEpisode, ok bool, err error) {
	guide, ok, err := s.ShowGuide(show.ID, GuideSource(show.ProviderIDs))
	if err != nil || !ok {
		return nil, ok, err
	}
	rows, err := s.db.Query(`SELECT season, episode, MAX(episode, episode_end) FROM items WHERE show_id=? AND kind='episode' AND season>0`, show.ID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	type key struct{ season, episode int }
	have := map[key]bool{}
	for rows.Next() {
		var season, first, last int
		if err := rows.Scan(&season, &first, &last); err != nil {
			return nil, false, err
		}
		for e := first; e <= last && e-first < 1000; e++ {
			have[key{season, e}] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	missing = []GuideEpisode{}
	for _, e := range guide {
		if !have[key{e.Season, e.Episode}] {
			missing = append(missing, e)
		}
	}
	return missing, true, nil
}
