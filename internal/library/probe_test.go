package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"lex/internal/store"
)

func TestStreamHDRMetadata(t *testing.T) {
	for _, tc := range []struct {
		fields, format  string
		profile, compat int
	}{
		{`{"pix_fmt":"yuv420p10le"}`, "", 0, 0},
		{`{"color_transfer":"arib-std-b67"}`, "HLG", 0, 0},
		{`{"codec_tag_string":"dvh1"}`, "DV", 0, 0},
		{`{"color_transfer":"smpte2084","side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40"}]}`, "HDR10+", 0, 0},
		{`{"color_transfer":"smpte2084","side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":8,"dv_bl_signal_compatibility_id":1}]}`, "DV+HDR10", 8, 1},
	} {
		var stream ffStream
		if err := json.Unmarshal([]byte(tc.fields), &stream); err != nil {
			t.Fatal(err)
		}
		if hdr, profile, compat := stream.HDRInfo(); hdr != tc.format || profile != tc.profile || compat != tc.compat {
			t.Errorf("%s: got %q, profile %d, compatibility %d", tc.fields, hdr, profile, compat)
		}
	}
}

func TestExternalSubsMatchesOnlyOwnSidecars(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"Alien.mkv", "Aliens.mkv", "Alien.en.srt", "Alien.srt", "Aliens.en.srt", "Alien_forced.fr.srt",
		"Show - 1.mkv", "Show - 1.en.srt", "Show - 10.en.srt", "Show - 12.srt",
		"Film.mkv", "Film Extended.mkv", "Film.en.srt", "Film Extended.en.srt",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		video string
		want  []string
	}{
		{"Alien.mkv", []string{"Alien.en.srt", "Alien.srt", "Alien_forced.fr.srt"}},
		{"Aliens.mkv", []string{"Aliens.en.srt"}},
		{"Show - 1.mkv", []string{"Show - 1.en.srt"}},
		{"Film.mkv", []string{"Film.en.srt"}},
		{"Film Extended.mkv", []string{"Film Extended.en.srt"}},
	} {
		t.Run(tc.video, func(t *testing.T) {
			var got []string
			for _, s := range ExternalSubs(filepath.Join(dir, tc.video)) {
				got = append(got, filepath.Base(s.ExternalPath))
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExternalSubIndexesAreStable(t *testing.T) {
	dir := t.TempDir()
	touch := func(n string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	touch("Movie.mkv")
	touch("Movie.fr.srt")
	index := func() map[string]int {
		m := map[string]int{}
		for _, s := range ExternalSubs(filepath.Join(dir, "Movie.mkv")) {
			if s.Index < ExternalSubBase || s.Index >= store.DownloadedSubBase {
				t.Fatalf("index %d out of range", s.Index)
			}
			m[filepath.Base(s.ExternalPath)] = s.Index
		}
		return m
	}
	before := index()["Movie.fr.srt"]
	touch("Movie.en.srt")
	touch("Movie.de.srt")
	after := index()
	if after["Movie.fr.srt"] != before {
		t.Fatalf("adding sidecars moved Movie.fr.srt from %d to %d", before, after["Movie.fr.srt"])
	}
	seen := map[int]bool{}
	for n, i := range after {
		if seen[i] {
			t.Fatalf("duplicate index %d (%s)", i, n)
		}
		seen[i] = true
	}
}

func TestExternalSubIndexCollisions(t *testing.T) {
	used := map[int]bool{}
	a := externalSubIndex("a.srt", used)
	// Fill every other slot; the next name must still get a free, unique one.
	for i := ExternalSubBase; i < store.DownloadedSubBase; i++ {
		if i != ExternalSubBase+500 {
			used[i] = true
		}
	}
	if b := externalSubIndex("b.srt", used); b != ExternalSubBase+500 || b == a {
		t.Fatalf("got %d, want the only free slot", b)
	}
	if c := externalSubIndex("c.srt", used); c != -1 {
		t.Fatalf("got %d with no free slots", c)
	}
}

// The folder listing is reused while the folder's mtime holds, and read
// again once it moves (a sidecar added, removed or renamed).
func TestExternalSubsReuseListing(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Film.mkv")
	os.WriteFile(video, nil, 0o644)
	os.WriteFile(filepath.Join(dir, "Film.en.srt"), []byte("1"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(dir, old, old)
	if n := len(ExternalSubs(video)); n != 1 {
		t.Fatalf("%d sidecars, want 1", n)
	}
	// Changed behind the cache's back with the mtime put back: the kept
	// listing is used (no read of the folder).
	os.WriteFile(filepath.Join(dir, "Film.fr.srt"), []byte("1"), 0o644)
	os.Chtimes(dir, old, old)
	if n := len(ExternalSubs(video)); n != 1 {
		t.Fatalf("%d sidecars, want the kept listing's 1", n)
	}
	// A real change moves the mtime.
	later := old.Add(time.Minute)
	os.Chtimes(dir, later, later)
	if n := len(ExternalSubs(video)); n != 2 {
		t.Fatalf("%d sidecars after the change, want 2", n)
	}
	// A folder changed just now isn't kept: a second change in the same
	// mtime tick would be missed.
	os.Chtimes(dir, time.Now(), time.Now())
	ExternalSubs(video)
	os.Remove(filepath.Join(dir, "Film.fr.srt"))
	os.Chtimes(dir, time.Now(), time.Now())
	if n := len(ExternalSubs(video)); n != 1 {
		t.Fatalf("%d sidecars after removing one, want 1", n)
	}
}
