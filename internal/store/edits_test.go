package store

import (
	"errors"
	"reflect"
	"testing"
)

func TestEditItemLocksFields(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, err := st.CreateLibrary("Movies", "movies", []string{"/srv/media"})
	if err != nil {
		t.Fatal(err)
	}
	m := &Item{LibraryID: lib.ID, Kind: "movie", Title: "home video 2003"}
	if _, err := st.InsertItem(m); err != nil {
		t.Fatal(err)
	}
	m.Title, m.Year, m.Overview, m.Poster, m.Genres = "Provider Title", 2001, "From the provider.", "url:p", []string{"Drama"}
	m.MetaStatus = MetaMatched
	if err := st.SaveMetadata(m); err != nil {
		t.Fatal(err)
	}
	get := func() *Item {
		t.Helper()
		it, err := st.Item(m.ID)
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	str := func(s string) *string { return &s }
	year := 1999
	genres := []string{"Home video"}
	if err := st.EditItem(m.ID, ItemEdit{Title: str("Grandma's 80th"), Year: &year, Genres: &genres, Poster: str("cache:mine.jpg")}); err != nil {
		t.Fatal(err)
	}
	it := get()
	if it.Title != "Grandma's 80th" || it.Year != 1999 || it.Poster != "cache:mine.jpg" || !reflect.DeepEqual(it.Genres, genres) {
		t.Fatalf("edit not written: %+v", it)
	}
	if it.SortTitle != SortTitle("Grandma's 80th") {
		t.Fatalf("sort title %q doesn't follow the edited title", it.SortTitle)
	}
	if want := []string{"genres", "poster", "title", "year"}; !reflect.DeepEqual(it.LockedFields, want) {
		t.Fatalf("locked = %v, want %v", it.LockedFields, want)
	}

	// A refresh writes what isn't locked and keeps the rest.
	it.Title, it.SortTitle, it.Year, it.Overview, it.Poster, it.Backdrop, it.Genres = "Newer Provider Title", "", 2002, "Newer overview.", "url:q", "url:b", []string{"Comedy"}
	if err := st.SaveMetadata(it); err != nil {
		t.Fatal(err)
	}
	it = get()
	if it.Title != "Grandma's 80th" || it.SortTitle != SortTitle("Grandma's 80th") || it.Year != 1999 || it.Poster != "cache:mine.jpg" || !reflect.DeepEqual(it.Genres, genres) {
		t.Fatalf("refresh overwrote a locked field: %+v", it)
	}
	if it.Overview != "Newer overview." || it.Backdrop != "url:b" {
		t.Fatalf("refresh skipped an unlocked field: overview %q backdrop %q", it.Overview, it.Backdrop)
	}
	// So does a rescan of an unmatched title.
	if _, err := st.DB().Exec(`UPDATE items SET meta_status=? WHERE id=?`, MetaNotFound, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.SetItemStructure(m.ID, "home video", 2003, 0, 0, 0, Hint{}); err != nil {
		t.Fatal(err)
	}
	if it = get(); it.Title != "Grandma's 80th" || it.Year != 1999 {
		t.Fatalf("rescan overwrote locked title/year: %q %d", it.Title, it.Year)
	}

	// A second edit of a locked field keeps the original for reset.
	if err := st.EditItem(m.ID, ItemEdit{Title: str("Grandma's 80th Birthday")}); err != nil {
		t.Fatal(err)
	}
	if err := st.EditItem(m.ID, ItemEdit{Reset: []string{"title", "poster"}}); err != nil {
		t.Fatal(err)
	}
	it = get()
	if it.Title != "Provider Title" || it.SortTitle != SortTitle("Provider Title") || it.Poster != "url:p" {
		t.Fatalf("reset didn't restore the originals: title %q sort %q poster %q", it.Title, it.SortTitle, it.Poster)
	}
	if it.MetaStatus != MetaPending {
		t.Fatalf("reset left meta_status %d, want pending", it.MetaStatus)
	}
	if want := []string{"genres", "year"}; !reflect.DeepEqual(it.LockedFields, want) {
		t.Fatalf("locked after reset = %v, want %v", it.LockedFields, want)
	}
	if err := st.EditItem(m.ID, ItemEdit{Reset: []string{"genres", "year"}}); err != nil {
		t.Fatal(err)
	}
	if it = get(); it.Year != 2001 || !reflect.DeepEqual(it.Genres, []string{"Drama"}) || it.LockedFields != nil {
		t.Fatalf("full reset: year %d genres %v locked %v", it.Year, it.Genres, it.LockedFields)
	}

	// A hand-set sort title is kept when the title changes.
	if err := st.EditItem(m.ID, ItemEdit{SortTitle: str("Birthday, Grandma")}); err != nil {
		t.Fatal(err)
	}
	if err := st.EditItem(m.ID, ItemEdit{Title: str("Another")}); err != nil {
		t.Fatal(err)
	}
	if it = get(); it.SortTitle != "Birthday, Grandma" {
		t.Fatalf("sort title = %q", it.SortTitle)
	}

	ep := &Item{LibraryID: lib.ID, Kind: "episode", Title: "Ep"}
	if _, err := st.InsertItem(ep); err != nil {
		t.Fatal(err)
	}
	if err := st.EditItem(ep.ID, ItemEdit{Title: str("x")}); !errors.Is(err, ErrNotEditable) {
		t.Fatalf("episode edit: %v", err)
	}
	if err := st.EditItem(m.ID, ItemEdit{Reset: []string{"cast"}}); err == nil {
		t.Fatal("reset of an unknown field passed")
	}
	if err := st.EditItem(m.ID, ItemEdit{Title: str("y"), Reset: []string{"title"}}); err == nil {
		t.Fatal("edit and reset of one field passed")
	}
	if err := st.EditItem(99999, ItemEdit{Title: str("y")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing item: %v", err)
	}
}
