package meta

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"lex/internal/logx"
	"lex/internal/store"
)

// A show's refresh stores its episode guide (specials left out), and the
// agent's run refreshes guides that are due.
func TestRefreshStoresGuide(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	lib, _ := st.CreateLibrary("TV", "shows", []string{"/tv"})
	showID, _ := st.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "show", Title: "Show", Path: "/tv/Show"})
	show, _ := st.Item(showID)
	show.ProviderIDs = map[string]string{"tvmaze": "1", "source": "tvmaze"}
	show.MetaStatus = store.MetaMatched
	st.SaveMetadata(show)
	s1, _ := st.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "season", ParentID: showID, ShowID: showID, Season: 1, Path: store.SeasonKey(show.Path, 1)})
	st.InsertItem(&store.Item{LibraryID: lib.ID, Kind: "episode", ParentID: s1, ShowID: showID, Season: 1, Episode: 1, Path: show.Path + "|S01E01"})

	num := func(n int) *int { return &n }
	a := NewAgent(st, NewImageCache(filepath.Join(t.TempDir(), "images")), logx.New(50, false))
	eps := []tvmazeEpisode{
		{Season: 1, Number: num(1), Name: "Pilot", Airdate: "2024-01-01"},
		{Season: 1, Number: num(2), Name: "Second", Airdate: "2024-01-08"},
		{Season: 1, Name: "A special", Airdate: "2024-01-09", Type: "significant_special"},
		{Season: 2, Number: num(1), Name: "Return"},
	}
	a.tvmaze.cache["1"] = eps
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // offline: everything comes from the cached episode list
	if err := a.refreshChildren(ctx, show, false, nil); err != nil {
		t.Fatal(err)
	}
	missing, ok, err := st.MissingEpisodes(show)
	if err != nil || !ok || len(missing) != 2 || missing[0].Title != "Second" || missing[0].AirDate != "2024-01-08" || missing[1].Season != 2 {
		t.Fatalf("missing %+v ok %v err %v", missing, ok, err)
	}

	// A pending-only pass (new files) doesn't refetch the guide.
	a.tvmaze.cache["1"] = eps[:1]
	if err := a.refreshChildren(ctx, show, true, nil); err != nil {
		t.Fatal(err)
	}
	if m, _, _ := st.MissingEpisodes(show); len(m) != 2 {
		t.Errorf("pending pass changed the guide: %+v", m)
	}

	// Fresh guides aren't due; one from another match is.
	states, _ := st.GuideStates()
	if len(states) != 1 || guideDue(states[0], time.Now()) {
		t.Fatalf("fresh guide due: %+v", states)
	}
	show.ProviderIDs = map[string]string{"tvmaze": "2", "source": "tvmaze"}
	st.SaveMetadata(show)
	a.tvmaze.cache["2"] = eps[:2]
	a.refreshStaleGuides(context.Background()) // the episode list is cached: no request is made
	if m, ok, _ := st.MissingEpisodes(show); !ok || len(m) != 1 || m[0].Title != "Second" {
		t.Errorf("after the stale refresh: %+v %v", m, ok)
	}
}

func TestGuideDue(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	pids := map[string]string{"tmdb": "5", "source": "tmdb"}
	ago := func(h int) int64 { return now.Add(-time.Duration(h) * time.Hour).Unix() }
	cases := []struct {
		name string
		g    store.GuideState
		want bool
	}{
		{"never fetched", store.GuideState{ProviderIDs: pids}, true},
		{"other match", store.GuideState{ProviderIDs: pids, Source: "tmdb:4", FetchedAt: ago(1)}, true},
		{"not a guide provider", store.GuideState{ProviderIDs: map[string]string{"radarr": "1", "source": "radarr"}}, false},
		{"airing, fetched today", store.GuideState{ProviderIDs: pids, Source: "tmdb:5", FetchedAt: ago(5), LastAir: "2026-12-20"}, false},
		{"airing, a day old", store.GuideState{ProviderIDs: pids, Source: "tmdb:5", FetchedAt: ago(23), LastAir: "2026-11-01"}, true},
		{"ended, a day old", store.GuideState{ProviderIDs: pids, Source: "tmdb:5", FetchedAt: ago(23), LastAir: "2019-05-19"}, false},
		{"ended, a week old", store.GuideState{ProviderIDs: pids, Source: "tmdb:5", FetchedAt: ago(7 * 24), LastAir: "2019-05-19"}, true},
	}
	for _, c := range cases {
		if got := guideDue(c.g, now); got != c.want {
			t.Errorf("%s: due %v, want %v", c.name, got, c.want)
		}
	}
}
