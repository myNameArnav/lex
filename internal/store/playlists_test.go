package store

import (
	"errors"
	"reflect"
	"testing"
)

func TestPlaylists(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	movies, err := st.CreateLibrary("Movies", "movies", []string{"/srv/movies"})
	if err != nil {
		t.Fatal(err)
	}
	shows, err := st.CreateLibrary("Shows", "shows", []string{"/srv/shows"})
	if err != nil {
		t.Fatal(err)
	}
	ann, err := st.CreateUser("ann", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := st.CreateUser("bob", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	add := func(it *Item, withFile bool) *Item {
		t.Helper()
		if _, err := st.InsertItem(it); err != nil {
			t.Fatal(err)
		}
		if withFile {
			if _, err := st.InsertFile(&File{ItemID: it.ID, LibraryID: it.LibraryID, Path: "/srv/" + it.Title, Size: 1, Mtime: 1}); err != nil {
				t.Fatal(err)
			}
		}
		return it
	}
	m1 := add(&Item{LibraryID: movies.ID, Kind: "movie", Title: "First"}, true)
	m2 := add(&Item{LibraryID: movies.ID, Kind: "movie", Title: "Second"}, true)
	show := add(&Item{LibraryID: shows.ID, Kind: "show", Title: "Show"}, false)
	s1 := add(&Item{LibraryID: shows.ID, Kind: "season", Title: "Season 1", ShowID: show.ID, ParentID: show.ID, Season: 1}, false)
	e2 := add(&Item{LibraryID: shows.ID, Kind: "episode", Title: "S1E2", ShowID: show.ID, ParentID: s1.ID, Season: 1, Episode: 2}, true)
	sp := add(&Item{LibraryID: shows.ID, Kind: "episode", Title: "Special", ShowID: show.ID, Season: 0, Episode: 1}, true)
	e1 := add(&Item{LibraryID: shows.ID, Kind: "episode", Title: "S1E1", ShowID: show.ID, ParentID: s1.ID, Season: 1, Episode: 1}, true)
	add(&Item{LibraryID: shows.ID, Kind: "episode", Title: "No file", ShowID: show.ID, ParentID: s1.ID, Season: 1, Episode: 3}, false)

	ids := func(items []*Item) []int64 {
		out := []int64{}
		for _, it := range items {
			out = append(out, it.ID)
		}
		return out
	}
	p, err := st.CreatePlaylist(ann.ID, "Marathon")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []*Item{m2, show, m1, e1} {
		if _, err := st.AddToPlaylist(ann.ID, p.ID, it); err != nil {
			t.Fatal(err)
		}
	}
	items, err := st.PlaylistItems(ann.ID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The show adds its episodes with files in order, specials last; e1
	// is there already, so adding it again changes nothing.
	if want := []int64{m2.ID, e1.ID, e2.ID, sp.ID, m1.ID}; !reflect.DeepEqual(ids(items), want) {
		t.Fatalf("items = %v, want %v", ids(items), want)
	}
	if items[1].ShowTitle != "Show" {
		t.Fatalf("episode row lacks its show title: %+v", items[1])
	}
	if p, _ = st.Playlist(ann.ID, p.ID); p.Count != 5 || p.CoverID != m2.ID {
		t.Fatalf("playlist = %+v", p)
	}

	// Someone else's playlist doesn't exist for them.
	if _, err := st.PlaylistItems(bob.ID, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob reads ann's playlist: %v", err)
	}
	if _, err := st.AddToPlaylist(bob.ID, p.ID, m1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob adds to ann's playlist: %v", err)
	}
	if err := st.RenamePlaylist(bob.ID, p.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob renames ann's playlist: %v", err)
	}
	if err := st.DeletePlaylist(bob.ID, p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bob deletes ann's playlist: %v", err)
	}
	if ps, _ := st.Playlists(bob.ID); len(ps) != 0 {
		t.Fatalf("bob lists %d playlists", len(ps))
	}

	// Reorder and remove; only titles in the playlist, once each.
	if err := st.SetPlaylistOrder(ann.ID, p.ID, []int64{m1.ID, e1.ID, m2.ID}); err != nil {
		t.Fatal(err)
	}
	if items, _ = st.PlaylistItems(ann.ID, p.ID); !reflect.DeepEqual(ids(items), []int64{m1.ID, e1.ID, m2.ID}) {
		t.Fatalf("after reorder: %v", ids(items))
	}
	if err := st.SetPlaylistOrder(ann.ID, p.ID, []int64{m1.ID, sp.ID}); err == nil {
		t.Fatal("order with a title not in the playlist passed")
	}
	if err := st.SetPlaylistOrder(ann.ID, p.ID, []int64{m1.ID, m1.ID}); err == nil {
		t.Fatal("order with a repeat passed")
	}

	// Without access to the shows library, its episodes are left out but
	// kept, also through a reorder.
	if err := st.SetLibraryAccess(ann.ID, false, []int64{movies.ID}); err != nil {
		t.Fatal(err)
	}
	if items, _ = st.PlaylistItems(ann.ID, p.ID); !reflect.DeepEqual(ids(items), []int64{m1.ID, m2.ID}) {
		t.Fatalf("restricted: %v", ids(items))
	}
	if err := st.SetPlaylistOrder(ann.ID, p.ID, []int64{m2.ID, m1.ID}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetLibraryAccess(ann.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if items, _ = st.PlaylistItems(ann.ID, p.ID); !reflect.DeepEqual(ids(items), []int64{m2.ID, m1.ID, e1.ID}) {
		t.Fatalf("after access returns: %v", ids(items))
	}

	// A removed title drops out; a deleted playlist takes its rows along.
	if _, err := st.DB().Exec(`DELETE FROM items WHERE id=?`, m2.ID); err != nil {
		t.Fatal(err)
	}
	if items, _ = st.PlaylistItems(ann.ID, p.ID); !reflect.DeepEqual(ids(items), []int64{m1.ID, e1.ID}) {
		t.Fatalf("after delete: %v", ids(items))
	}
	if _, err := st.AddToPlaylist(ann.ID, p.ID, &Item{ID: 1, Kind: "collection"}); !errors.Is(err, ErrNotPlayable) {
		t.Fatalf("collection add: %v", err)
	}
	if err := st.DeletePlaylist(ann.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	st.DB().QueryRow(`SELECT COUNT(*) FROM playlist_items`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d playlist rows left after delete", n)
	}
}
