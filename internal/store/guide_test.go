package store

import (
	"slices"
	"testing"
)

// The missing list is the guide minus what's on disk, a multi-episode
// file covering its whole range; a guide from an older match isn't used.
func TestMissingEpisodes(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.CreateLibrary("TV", "shows", []string{"/tv"})
	showID, _ := st.InsertItem(&Item{LibraryID: lib.ID, Kind: "show", Title: "Show", Path: "/tv/Show"})
	show, _ := st.Item(showID)
	show.ProviderIDs = map[string]string{"tmdb": "7", "source": "tmdb"}
	show.MetaStatus = MetaMatched
	if err := st.SaveMetadata(show); err != nil {
		t.Fatal(err)
	}
	s1, _ := st.InsertItem(&Item{LibraryID: lib.ID, Kind: "season", ParentID: showID, ShowID: showID, Season: 1, Path: SeasonKey(show.Path, 1)})
	for _, e := range [][2]int{{1, 0}, {2, 3}, {6, 0}} {
		st.InsertItem(&Item{LibraryID: lib.ID, Kind: "episode", ParentID: s1, ShowID: showID, Season: 1, Episode: e[0], EpisodeEnd: e[1], Path: show.Path + "|x" + string(rune('a'+e[0]))})
	}

	if _, ok, err := st.MissingEpisodes(show); ok || err != nil {
		t.Fatalf("no guide yet: ok %v err %v", ok, err)
	}
	var guide []GuideEpisode
	for e := 1; e <= 6; e++ {
		guide = append(guide, GuideEpisode{Season: 1, Episode: e, Title: "T", AirDate: "2024-01-0" + string(rune('0'+e))})
	}
	guide = append(guide, GuideEpisode{Season: 2, Episode: 1, Title: "Next"}, GuideEpisode{Season: 0, Episode: 1, Title: "Special"})
	if err := st.SetShowGuide(showID, "tmdb:7", guide); err != nil {
		t.Fatal(err)
	}
	missing, ok, err := st.MissingEpisodes(show)
	if err != nil || !ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
	var got []string
	for _, e := range missing {
		got = append(got, string(rune('0'+e.Season))+"x"+string(rune('0'+e.Episode)))
	}
	if want := []string{"1x4", "1x5", "2x1"}; !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}

	states, _ := st.GuideStates()
	if len(states) != 1 || states[0].Source != "tmdb:7" || states[0].LastAir != "2024-01-06" || states[0].FetchedAt == 0 {
		t.Errorf("states %+v", states)
	}

	// Rematched elsewhere: the old guide no longer applies.
	show.ProviderIDs = map[string]string{"tvmaze": "9", "source": "tvmaze"}
	st.SaveMetadata(show)
	if _, ok, _ := st.MissingEpisodes(show); ok {
		t.Error("guide from the old match used")
	}
	// Replacing a guide drops the old episodes; deleting the show drops it.
	st.SetShowGuide(showID, "tvmaze:9", guide[:1])
	if g, ok, _ := st.ShowGuide(showID, "tvmaze:9"); !ok || len(g) != 1 {
		t.Errorf("replaced guide: %v %v", g, ok)
	}
	if _, err := st.db.Exec(`DELETE FROM items WHERE id=?`, showID); err != nil {
		t.Fatal(err)
	}
	var n int
	st.db.QueryRow(`SELECT (SELECT COUNT(*) FROM show_guides)+(SELECT COUNT(*) FROM show_episodes)`).Scan(&n)
	if n != 0 {
		t.Errorf("%d guide rows left after the show was deleted", n)
	}
}
