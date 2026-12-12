package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// The search index: an FTS5 table of every item's titles, cast names and
// genres, keyed by item id and kept in step with items by triggers. Words
// are folded for case and accents (unicode61) and matched by prefix.

// searchIndexVersion names the index's shape: a database built with
// another one is re-indexed on open.
const searchIndexVersion = "1"

// ftsRow is the index row of the item the alias names: cast names and
// genres come out of their JSON, skipping anything that isn't valid.
func ftsRow(a string) string {
	return fmt.Sprintf(`%[1]s.id, %[1]s.title, %[1]s.original_title,
		COALESCE((SELECT group_concat(CASE WHEN j.type='object' THEN json_extract(j.value,'$.name') END,' ')
			FROM json_each(CASE WHEN json_valid(%[1]s.cast_json) THEN %[1]s.cast_json ELSE '[]' END) j),''),
		COALESCE((SELECT group_concat(CASE WHEN j.type='text' THEN j.value END,' ')
			FROM json_each(CASE WHEN json_valid(%[1]s.genres) THEN %[1]s.genres ELSE '[]' END) j),'')`, a)
}

var searchSchema = `
CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(title, original_title, people, genres,
	tokenize='unicode61 remove_diacritics 2', prefix='2 3');
CREATE TRIGGER IF NOT EXISTS items_fts_insert AFTER INSERT ON items BEGIN
	INSERT INTO items_fts(rowid,title,original_title,people,genres) SELECT ` + ftsRow("new") + `;
END;
CREATE TRIGGER IF NOT EXISTS items_fts_delete AFTER DELETE ON items BEGIN
	DELETE FROM items_fts WHERE rowid=old.id;
END;
CREATE TRIGGER IF NOT EXISTS items_fts_update AFTER UPDATE OF title,original_title,cast_json,genres ON items BEGIN
	DELETE FROM items_fts WHERE rowid=old.id;
	INSERT INTO items_fts(rowid,title,original_title,people,genres) SELECT ` + ftsRow("new") + `;
END;
`

// migrateSearch creates the search index and fills it when it is new, of
// an older version, or out of step with items.
func migrateSearch(db *sql.DB) error {
	if _, err := db.Exec(searchSchema); err != nil {
		return err
	}
	var version string
	var items, indexed int
	if err := db.QueryRow(`SELECT COALESCE((SELECT value FROM kv WHERE key='search_index'),''),
		(SELECT COUNT(*) FROM items), (SELECT COUNT(*) FROM items_fts)`).Scan(&version, &items, &indexed); err != nil {
		return err
	}
	if version == searchIndexVersion && items == indexed {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM items_fts`,
		`INSERT INTO items_fts(rowid,title,original_title,people,genres) SELECT ` + ftsRow("items") + ` FROM items`,
		`INSERT INTO kv(key,value) VALUES('search_index','` + searchIndexVersion + `') ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const (
	// ftsCond limits a list to the items the search index matches (:fts).
	ftsCond = `i.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH :fts)`
	// ftsTitleFirst orders items whose titles match (:ftstitle) first.
	ftsTitleFirst = `CASE WHEN i.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH :ftstitle) THEN 0 ELSE 1 END`
	// likeCond matches the title or original title against :q, literally:
	// % and _ in the term are not wildcards. It reads the titles from the
	// index, which is far smaller to scan than items.
	likeCond = `i.id IN (SELECT rowid FROM items_fts WHERE title LIKE :q ESCAPE '\' OR original_title LIKE :q ESCAPE '\')`
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func likePattern(term string) string { return "%" + likeEscaper.Replace(term) + "%" }

// ftsQuery turns a search term into an FTS5 query: every word must start a
// word of the item, in any order and any indexed column. A word is quoted,
// so it is never query syntax; punctuation inside one ("spider-man") makes
// it a phrase. Words with nothing to index are dropped, and a term without
// any gives "" (search by substring instead).
func ftsQuery(term string) string {
	var parts []string
	for _, w := range strings.Fields(term) {
		if !strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " ")
}

// ftsTitleQuery limits an ftsQuery to the title columns.
func ftsTitleQuery(q string) string { return "{title original_title} : (" + q + ")" }

// SearchResults is what a search finds, by kind: movies and shows by title
// (matching titles first), episodes by air date. Totals counts every match
// per kind ("movie", "show", "episode"), not just the ones returned.
type SearchResults struct {
	Movies, Shows, Episodes []*Item
	Totals                  map[string]int
}

// Search finds movies, shows and episodes that user uid may see, up to
// limits[kind] of each (default 40, at most 500), ordered as ListItems would
// list each kind, and counts all matches per kind. It matches the index once
// for all three kinds and counts them in one grouped query; the kinds that
// finds nothing of are matched by substring the same way (ListItems'
// fallback), again in one query each.
func (s *Store) Search(uid int64, term string, limits map[string]int) (SearchResults, error) {
	res := SearchResults{Totals: map[string]int{}}
	if strings.TrimSpace(term) == "" {
		return res, nil
	}
	lim := func(kind string) int {
		n := limits[kind]
		if n <= 0 {
			n = 40
		}
		return min(n, 500)
	}
	args := []any{sql.Named("uid", uid), sql.Named("lm", lim("movie")), sql.Named("ls", lim("show")), sql.Named("le", lim("episode"))}
	fts := ftsQuery(term)
	match, titleFirst := likeCond, ""
	if fts != "" {
		match, titleFirst = ftsCond, ftsTitleFirst
		args = append(args, sql.Named("fts", fts), sql.Named("ftstitle", ftsTitleQuery(fts)))
	} else {
		args = append(args, sql.Named("q", likePattern(term)))
	}
	scope := func(match, kinds string) string {
		return match + ` AND ` + libAccess + ` AND i.kind IN (` + kinds + `) AND (i.kind='episode' OR i.parent_id IS NULL)`
	}
	run := func(match, titleFirst, kinds string) ([]*Item, error) {
		// Rank within each kind as ListItems would order it, keep the first
		// limits of each, and return them kind by kind in that order.
		order := `CASE WHEN i.kind='episode' THEN i.premiere END, i.sort_title`
		if titleFirst != "" {
			order = titleFirst + ", " + order
		}
		ranked := `WITH r AS (SELECT i.id, i.kind k, ROW_NUMBER() OVER (PARTITION BY i.kind ORDER BY ` + order + `) n
			FROM items i WHERE ` + scope(match, kinds) + `)
		`
		// Within a kind, the same order as the ranking.
		where := `WHERE i.id IN (SELECT id FROM r WHERE n <= CASE k WHEN 'movie' THEN :lm WHEN 'show' THEN :ls ELSE :le END) ORDER BY ` + order
		return s.queryItemsUD(ranked+udSelectCols(cardCols, where), args...)
	}
	count := func(match, kinds string) error {
		rows, err := s.db.Query(`SELECT i.kind, COUNT(*) FROM items i WHERE `+scope(match, kinds)+` GROUP BY i.kind`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var n int
			if err := rows.Scan(&kind, &n); err != nil {
				return err
			}
			res.Totals[kind] = n
		}
		return rows.Err()
	}
	split := func(items []*Item) {
		for _, it := range items {
			switch it.Kind {
			case "movie":
				res.Movies = append(res.Movies, it)
			case "show":
				res.Shows = append(res.Shows, it)
			case "episode":
				res.Episodes = append(res.Episodes, it)
			}
		}
	}
	pass := func(match, titleFirst, kinds string) error {
		items, err := run(match, titleFirst, kinds)
		if err != nil {
			return err
		}
		split(items)
		if len(items) == 0 {
			return nil // nothing to count
		}
		return count(match, kinds)
	}
	if err := pass(match, titleFirst, `'movie','show','episode'`); err != nil || fts == "" {
		return res, err
	}
	// Kinds the index found nothing of: substring match, in one query.
	var missing []string
	for _, kind := range []string{"movie", "show", "episode"} {
		if res.Totals[kind] == 0 {
			missing = append(missing, "'"+kind+"'")
		}
	}
	if len(missing) > 0 {
		args = append(args, sql.Named("q", likePattern(term)))
		return res, pass(likeCond, "", strings.Join(missing, ","))
	}
	return res, nil
}

// PersonHit is someone in the cast or crew of the titles a search found:
// their name as the metadata spells it, how many titles list them, and the
// first title with their picture (ImageItem 0 when none has one).
type PersonHit struct {
	Name       string
	Titles     int
	ImageItem  int64
	ImageAt    int64
	ImageIndex int
}

// SearchPeople finds cast and crew whose names match term the way titles
// do (every word starts a word of the name), in the movies and shows user
// uid may see. The index narrows the titles to read; their cast lists are
// then matched name by name. Most titles first, then by name.
func (s *Store) SearchPeople(uid int64, term string, limit int) ([]PersonHit, error) {
	fts := ftsQuery(term)
	words := strings.FieldsFunc(foldName(term), notWordRune)
	if fts == "" || len(words) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT i.id, i.updated_at, i.cast_json FROM items i
		WHERE i.parent_id IS NULL AND i.kind IN ('movie','show') AND `+libAccess+`
		AND i.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH :fts)
		LIMIT 500`, sql.Named("uid", uid), sql.Named("fts", "{people} : ("+fts+")"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byName := map[string]*PersonHit{}
	var order []*PersonHit
	for rows.Next() {
		var id, at int64
		var castJSON sql.NullString
		if err := rows.Scan(&id, &at, &castJSON); err != nil {
			return nil, err
		}
		var cast []Person
		if json.Unmarshal([]byte(castJSON.String), &cast) != nil {
			continue
		}
		seen := map[string]bool{} // one count per title, whatever the roles
		for i, p := range cast {
			key := foldName(p.Name)
			if key == "" || seen[key] || !nameMatches(key, words) {
				continue
			}
			seen[key] = true
			h := byName[key]
			if h == nil {
				h = &PersonHit{Name: p.Name}
				byName[key] = h
				order = append(order, h)
			}
			h.Titles++
			if h.ImageItem == 0 && p.Image != "" {
				h.ImageItem, h.ImageAt, h.ImageIndex = id, at, i
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(order, func(a, b int) bool {
		if order[a].Titles != order[b].Titles {
			return order[a].Titles > order[b].Titles
		}
		return order[a].Name < order[b].Name
	})
	out := make([]PersonHit, 0, min(limit, len(order)))
	for _, h := range order[:min(limit, len(order))] {
		out = append(out, *h)
	}
	return out, nil
}

// foldName lowercases a name and drops accents from Latin letters, as the
// index does, so "Timothée" matches "timothee".
func foldName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := accentFold[r]; ok {
			b.WriteRune(f)
		} else {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

var accentFold = func() map[rune]rune {
	m := map[rune]rune{}
	for base, list := range map[rune]string{'a': "àáâãäåā", 'c': "çć", 'e': "èéêëē", 'i': "ìíîïī", 'n': "ñń", 'o': "òóôõöøō", 'u': "ùúûüū", 'y': "ýÿ", 's': "śš", 'z': "źżž"} {
		for _, r := range list {
			m[r] = base
		}
	}
	return m
}()

// nameMatches: every search word starts a word of the (folded) name.
func nameMatches(name string, words []string) bool {
	parts := strings.FieldsFunc(name, notWordRune)
	for _, w := range words {
		ok := false
		for _, p := range parts {
			if strings.HasPrefix(p, w) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func notWordRune(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }
