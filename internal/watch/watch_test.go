package watch

import (
	"slices"
	"sync"
	"testing"
	"time"

	"lex/internal/logx"
)

func TestRelevant(t *testing.T) {
	cases := []struct {
		name string
		dir  bool
		want bool
	}{
		{"Movie (2020).mkv", false, true},
		{"Movie (2020).mkv.part", false, false},
		{"Movie (2020).mkv.!qB", false, false},
		{".Movie (2020).mkv.Xy12ab", false, false}, // rsync's temporary copy
		{"Movie (2020).en.srt", false, false},
		{"poster.jpg", false, false},
		{"Season 1", true, true},
		{"Extras", true, true},
		{"@eaDir", true, false},
		{".git", true, false},
		{"BDMV", true, false},
	}
	for _, c := range cases {
		if got := relevant(c.name, c.dir); got != c.want {
			t.Errorf("relevant(%q, dir %v) = %v", c.name, c.dir, got)
		}
	}
}

func TestOwners(t *testing.T) {
	libs := []Lib{{ID: 1, Paths: []string{"/m/movies"}}, {ID: 2, Paths: []string{"/m/tv", "/n/tv/"}}, {ID: 3, Paths: []string{"/m"}}}
	for path, want := range map[string][]int64{
		"/m/movies/A/a.mkv": {1, 3},
		"/m/moviesX/a.mkv":  {3},
		"/n/tv/Show":        {2},
		"/other":            nil,
	} {
		if got := owners(libs, path); !slices.Equal(got, want) {
			t.Errorf("owners(%q) = %v, want %v", path, got, want)
		}
	}
}

// A burst of changes is one scan, once the library is quiet.
func TestDebounce(t *testing.T) {
	var mu sync.Mutex
	var got []int64
	w := New(logx.New(10, false), func(id int64) { mu.Lock(); got = append(got, id); mu.Unlock() })
	w.debounce = 150 * time.Millisecond
	for range 5 {
		w.changed(7)
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("scanned while changes kept coming: %v", got)
	}
	mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(got, []int64{7}) {
		t.Fatalf("scans %v, want [7]", got)
	}
}
