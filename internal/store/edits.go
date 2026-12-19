package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Hand edits: an admin can set a movie's or show's details and artwork
// themselves (Edit details). Every edited field is locked: metadata
// refreshes, Fix match and rescans keep it until the admin resets it.
// items.locked_fields is a JSON object of the locked fields, each with the
// value it had before the first edit, which a reset puts back.

// editableCols maps the fields an admin can edit (Item.LockedFields names)
// to their columns.
var editableCols = map[string]string{
	"title":     "title",
	"sortTitle": "sort_title",
	"year":      "year",
	"overview":  "overview",
	"genres":    "genres",
	"poster":    "poster",
	"backdrop":  "backdrop",
}

// EditableField reports whether name is a field Edit details can set.
func EditableField(name string) bool {
	_, ok := editableCols[name]
	return ok
}

// lockedSQL is true in an UPDATE of items when any of fields is locked.
func lockedSQL(fields ...string) string {
	return `EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(items.locked_fields) THEN items.locked_fields ELSE '{}' END)
		WHERE key IN ('` + strings.Join(fields, "','") + `'))`
}

// keepLocked is an UPDATE assignment of col to the next argument, unless
// one of fields is locked. The sort title follows the title, so a locked
// title keeps it too.
func keepLocked(col string, fields ...string) string {
	return fmt.Sprintf(`%s=CASE WHEN %s THEN %s ELSE ? END`, col, lockedSQL(fields...), col)
}

// ItemEdit is a hand edit of a movie or show. Nil fields are left as they
// are; set ones are written and locked. Reset unlocks fields (metadata
// fills them in again on its next run).
type ItemEdit struct {
	Title, SortTitle, Overview *string
	Year                       *int
	Genres                     *[]string
	Poster, Backdrop           *string // image references
	Reset                      []string
}

// ErrNotEditable is returned for items Edit details doesn't cover.
var ErrNotEditable = errors.New("only movies and shows can be edited")

// editOrder is the order fields are read and written in.
var editOrder = []string{"title", "sortTitle", "year", "overview", "genres", "poster", "backdrop"}

// lockedNames lists the fields locked_fields locks, sorted.
func lockedNames(lockedJSON string) []string {
	var m map[string]json.RawMessage
	jsonInto(lockedJSON, &m)
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// EditItem applies e to a movie or show. Reset fields get back the value
// they had before their first edit, and the item is marked for a metadata
// refresh, which fills in newer provider details.
func (s *Store) EditItem(id int64, e ItemEdit) error {
	for _, f := range e.Reset {
		if !EditableField(f) {
			return fmt.Errorf("unknown field %q", f)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var kind, lockedJSON, title, sortTitle, overview, genres, poster, backdrop string
	var year int
	err = tx.QueryRow(`SELECT kind, locked_fields, title, sort_title, year, overview, genres, poster, backdrop FROM items WHERE id=?`, id).
		Scan(&kind, &lockedJSON, &title, &sortTitle, &year, &overview, &genres, &poster, &backdrop)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind != "movie" && kind != "show" {
		return ErrNotEditable
	}
	current := map[string]any{"title": title, "sortTitle": sortTitle, "year": year, "overview": overview,
		"genres": genres, "poster": poster, "backdrop": backdrop}
	locked := map[string]json.RawMessage{}
	jsonInto(lockedJSON, &locked)
	if locked == nil {
		locked = map[string]json.RawMessage{}
	}
	values := map[string]any{}
	if e.Title != nil {
		values["title"] = *e.Title
	}
	if e.SortTitle != nil {
		values["sortTitle"] = *e.SortTitle
	}
	if e.Year != nil {
		values["year"] = *e.Year
	}
	if e.Overview != nil {
		values["overview"] = *e.Overview
	}
	if e.Genres != nil {
		values["genres"] = jsonString(nonNil(*e.Genres))
	}
	if e.Poster != nil {
		values["poster"] = *e.Poster
	}
	if e.Backdrop != nil {
		values["backdrop"] = *e.Backdrop
	}
	for _, f := range e.Reset {
		if _, set := values[f]; set {
			return fmt.Errorf("%s is both edited and reset", f)
		}
		old, ok := locked[f]
		if !ok {
			continue
		}
		delete(locked, f)
		if f == "year" {
			var y int
			json.Unmarshal(old, &y)
			values[f] = y
		} else {
			var v string
			json.Unmarshal(old, &v)
			values[f] = v
		}
	}
	for _, f := range editOrder {
		if _, set := values[f]; !set || slices.Contains(e.Reset, f) {
			continue
		}
		if _, ok := locked[f]; !ok {
			b, _ := json.Marshal(current[f])
			locked[f] = b
		}
	}
	// The sort title follows the title unless it's set by hand.
	if t, ok := values["title"]; ok {
		if _, set := values["sortTitle"]; !set {
			if _, own := locked["sortTitle"]; !own {
				values["sortTitle"] = SortTitle(t.(string))
			}
		}
	}
	if st, ok := values["sortTitle"]; ok && st == "" {
		t, _ := values["title"].(string)
		if t == "" {
			t = title
		}
		values["sortTitle"] = SortTitle(t)
	}
	sets, args := []string{}, []any{}
	for _, f := range editOrder {
		if v, ok := values[f]; ok {
			sets = append(sets, editableCols[f]+"=?")
			args = append(args, v)
		}
	}
	if len(e.Reset) > 0 {
		sets = append(sets, "meta_status=?")
		args = append(args, MetaPending)
	}
	sets = append(sets, "locked_fields=?", "updated_at=?")
	args = append(args, jsonString(locked), now(), id)
	if _, err := tx.Exec(`UPDATE items SET `+strings.Join(sets, ",")+` WHERE id=?`, args...); err != nil {
		return err
	}
	return tx.Commit()
}
