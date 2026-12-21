package api

import (
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"testing"

	"lex/internal/meta"
	"lex/internal/store"
)

// Titles no provider has artwork for get a frame of the video as backdrop
// and a 2:3 crop of it as poster.
func TestFrameArtwork(t *testing.T) {
	s, _ := securityServer(t)
	s.Images = meta.NewImageCache(t.TempDir())
	s.thumbSem = make(chan struct{}, 1)
	lib, err := s.St.CreateLibrary("Mixed", "movies", []string{"/srv/media"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(it *store.Item) *store.Item {
		t.Helper()
		it.LibraryID = lib.ID
		if _, err := s.St.InsertItem(it); err != nil {
			t.Fatal(err)
		}
		return it
	}
	// writeFrame stands in for ffmpeg: generateThumb serves what's there.
	writeFrame := func(id int64) {
		t.Helper()
		f, err := os.Create(s.Images.ThumbPath(id))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 640, 360)), nil); err != nil {
			t.Fatal(err)
		}
	}
	size := func(p string) (int, int) {
		t.Helper()
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		c, _, err := image.DecodeConfig(f)
		if err != nil {
			t.Fatal(err)
		}
		return c.Width, c.Height
	}

	home := add(&store.Item{Kind: "movie", Title: "Home Video", MetaStatus: store.MetaNotFound})
	if got := s.imageRef(home, "poster"); got != "gen-poster:" {
		t.Fatalf("unmatched movie poster ref = %q", got)
	}
	if got := s.imageRef(home, "backdrop"); got != "gen:" {
		t.Fatalf("unmatched movie backdrop ref = %q", got)
	}
	writeFrame(home.ID)
	p, err := s.resolveImage(context.Background(), home, "gen-poster:")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(p); w != 240 || h != 360 {
		t.Fatalf("frame poster is %dx%d, want 240x360", w, h)
	}
	p, err = s.resolveImage(context.Background(), home, "gen:")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(p); w != 640 || h != 360 {
		t.Fatalf("frame backdrop is %dx%d, want 640x360", w, h)
	}
	s.Images.ForgetThumb(home.ID)
	if _, err := os.Stat(s.Images.FramePosterPath(home.ID)); !os.IsNotExist(err) {
		t.Fatalf("ForgetThumb kept the frame poster: %v", err)
	}

	// Real artwork wins, and nothing is grabbed while metadata is pending.
	matched := add(&store.Item{Kind: "movie", Title: "Matched", MetaStatus: store.MetaMatched})
	matched.Poster, matched.Backdrop = "cache:p.jpg", "cache:b.jpg"
	if got := s.imageRef(matched, "poster"); got != "cache:p.jpg" {
		t.Fatalf("matched poster ref = %q", got)
	}
	if got := s.imageRef(matched, "backdrop"); got != "cache:b.jpg" {
		t.Fatalf("matched backdrop ref = %q", got)
	}
	pending := add(&store.Item{Kind: "movie", Title: "Pending", MetaStatus: store.MetaPending})
	if got := s.imageRef(pending, "poster"); got != "" {
		t.Fatalf("pending poster ref = %q", got)
	}

	// A show's frame comes from its first regular episode.
	show := add(&store.Item{Kind: "show", Title: "Fansub Show", MetaStatus: store.MetaNotFound})
	if got := s.imageRef(show, "series"); got != "" {
		t.Fatalf("spoiler art generated a frame: %q", got)
	}
	art := &store.Item{Kind: "show", Poster: "cache:poster.jpg", Backdrop: "cache:backdrop.jpg"}
	if got := s.imageRef(art, "series"); got != art.Backdrop {
		t.Fatalf("series backdrop: %q", got)
	}
	art.Backdrop = ""
	if got := s.imageRef(art, "series"); got != art.Poster {
		t.Fatalf("series poster: %q", got)
	}
	art.Kind = "episode"
	if got := s.imageRef(art, "series"); got != "" {
		t.Fatalf("episode supplied series art: %q", got)
	}
	if got := s.imageRef(show, "poster"); got != "gen-poster:" {
		t.Fatalf("unmatched show poster ref = %q", got)
	}
	var first int64
	for _, ep := range []struct{ season, episode int }{{0, 1}, {1, 2}, {1, 1}, {2, 1}} {
		e := add(&store.Item{Kind: "episode", Title: "Ep", ShowID: show.ID, Season: ep.season, Episode: ep.episode})
		id, err := s.St.InsertFile(&store.File{ItemID: e.ID, LibraryID: lib.ID, Path: fmt.Sprintf("/srv/media/s%de%d.mkv", ep.season, ep.episode), Size: 1, Mtime: 1})
		if err != nil {
			t.Fatal(err)
		}
		if ep.season == 1 && ep.episode == 1 {
			first = id
		}
	}
	f, err := s.St.FirstEpisodeFile(show.ID)
	if err != nil || f == nil || f.ID != first {
		t.Fatalf("FirstEpisodeFile = %+v, %v; want file %d (S01E01)", f, err, first)
	}

	// Replacing that episode's file drops the show's frame art too.
	writeFrame(show.ID)
	if _, err := s.resolveImage(context.Background(), show, "gen-poster:"); err != nil {
		t.Fatal(err)
	}
	s.FileChanged(f)
	for _, p := range []string{s.Images.ThumbPath(show.ID), s.Images.FramePosterPath(show.ID)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s survived the file change: %v", p, err)
		}
	}

	if _, err := s.St.UpdateConfig(func(c *store.Config) error { c.GenerateThumbs = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := s.imageRef(home, "poster"); got != "" {
		t.Fatalf("poster ref with thumbnails off = %q", got)
	}
}
