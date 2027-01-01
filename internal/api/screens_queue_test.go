package api

import (
	"slices"
	"strings"
	"testing"

	"lex/internal/store"
)

func queueTest(t *testing.T) *remoteTest {
	return plonkTest(t, "h264", audio("aac", "eng"))
}

func (r *remoteTest) onEpisode(i int) screenPlayView {
	r.Helper()
	return r.until("episode "+itoa(int64(i+1)), func(v screenPlayView) bool { return v.ItemID == r.eps[i] && v.State == "playing" })
}

func (r *remoteTest) saved(i int) *store.UserData {
	u, _ := r.s.St.TokenUser(r.token)
	it, _ := r.s.St.ItemForUser(r.eps[i], u.ID)
	return it.UserData
}

func (r *remoteTest) get(url string) int {
	return adminRequest(r.T, r.h, "", "GET", strings.TrimPrefix(url, "http://127.0.0.1:8420"), "").Code
}

// The TV has the next episode too, goes on to it at the end and is then sent
// it properly.
func TestScreenQueue(t *testing.T) {
	r := queueTest(t)
	r.play(r.eps[0], `,"autoplay":true`)
	l := r.last()
	if l.Next == nil || !l.Autoplay || l.Next.Title != "Show · S01E02 · Secret" {
		t.Fatalf("load = %+v, next %+v", l, l.Next)
	}
	// The TV has no cookie: the addresses open these files and nothing else.
	if c := r.get(l.Next.URL); c != 200 {
		t.Errorf("the next file: %d", c)
	}
	for _, bad := range []string{strings.Replace(l.Next.URL, "k=", "k=x", 1), strings.Split(l.Next.URL, "?")[0]} {
		if c := r.get(bad); c != 401 {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if c := r.get(strings.Replace(l.Next.URL, "/file/"+itoa(r.eps[1]), "/file/"+itoa(r.eps[2]), 1)); c != 404 {
		t.Errorf("the one after the next: %d", c)
	}
	r.tv.At(999)
	r.until("the end", func(v screenPlayView) bool { return v.Position >= 999 })
	r.tv.Advance()
	r.onEpisode(1)
	// At its end there is nothing to resume. (It doesn't count as watched
	// either: this test skipped there.)
	if u := r.saved(0); u != nil && u.Position > 0 {
		t.Errorf("the first was saved as %+v", u)
	}
	if n := len(r.tv.Loads()); n != 2 || r.last().Next == nil {
		t.Errorf("%d loads, last %+v", n, r.last())
	}
	// Early, with the TV's remote. Nothing follows the last.
	r.tv.At(300)
	r.until("at 300", func(v screenPlayView) bool { return v.Position >= 300 })
	r.tv.Advance()
	r.onEpisode(2)
	if u := r.saved(1); u == nil || u.Played || u.Position < 300 {
		t.Errorf("the second was saved as %+v", u)
	}
	if r.last().Next != nil {
		t.Error("something follows the last episode")
	}
	key := l.Next.URL
	r.control(`{"action":"stop"}`, 200)
	if c := r.get(key); c != 401 {
		t.Errorf("after the end the address answers %d", c)
	}
}

// A TV told to stop at the end of this video says that it ended, not that it
// went on.
func TestScreenQueueStays(t *testing.T) {
	r := queueTest(t)
	r.play(r.eps[0], `,"autoplay":true`)
	r.tv.At(999)
	r.tv.Finish()
	eventually(t, "the end", func() bool { _, on := playingNow(t, r.h, r.token); return !on })
	if n := len(r.tv.Loads()); n != 1 {
		t.Errorf("%d loads", n)
	}
}

func TestScreenQueueRefused(t *testing.T) {
	r := queueTest(t)
	r.tv.NoQueues = true
	r.play(r.eps[0], `,"autoplay":true`)
	r.whole(1)
	r.tv.At(999)
	r.tv.Finish()
	r.onEpisode(1)
	r.whole(2)
}

// Without autoplay the next episode is there to choose, and one the TV can't
// play isn't.
func TestScreenQueueOffer(t *testing.T) {
	r := queueTest(t)
	r.play(r.eps[0], "")
	if l := r.last(); l.Next == nil || l.Autoplay {
		t.Errorf("load = %+v", l)
	}
	r.control(`{"action":"stop"}`, 200)
	files, _ := r.s.St.ItemFiles(r.eps[1])
	info := *files[0].Info
	info.Streams = slices.Clone(info.Streams)
	info.Streams[0].Codec = "av1"
	if err := r.s.St.SaveProbe(files[0].ID, &info, ""); err != nil {
		t.Fatal(err)
	}
	r.play(r.eps[0], "")
	if l := r.last(); l.Next != nil {
		t.Errorf("next = %+v", l.Next)
	}
}

func TestScreenChapters(t *testing.T) {
	r := queueTest(t)
	files, _ := r.s.St.ItemFiles(r.eps[0])
	info := *files[0].Info
	info.Chapters = []store.Chapter{{Start: 0, End: 60, Title: "Cold open"}, {Start: 61, End: 150, Title: "OP"},
		{Start: 150, End: 900, Title: "The butler"}, {Start: 900, End: 1000}}
	if err := r.s.St.SaveProbe(files[0].ID, &info, ""); err != nil {
		t.Fatal(err)
	}
	r.segment(r.eps[0], "intro", 60, 120)
	r.segment(r.eps[0], "credits", 950, 1000)
	r.play(r.eps[0], "")
	want := []string{"0-60 Cold open", "60-120 Intro (Skip intro)", "120-150 OP", "150-900 The butler", "900-950 Chapter 4", "950-1000 Credits (Skip credits)"}
	if got := r.last().Chapters; !slices.Equal(got, want) {
		t.Errorf("chapters %q", got)
	}
	r.control(`{"action":"stop"}`, 200)
	r.play(r.eps[0], `,"hideSpoilers":true`)
	l := r.last()
	if s := strings.Join(l.Chapters, " "); strings.Contains(s, "butler") || !strings.Contains(s, "Skip intro") || strings.Contains(l.Title+l.Next.Title, "Secret") {
		t.Errorf("gives away: %s, %s, then %s", s, l.Title, l.Next.Title)
	}
	if l.Art == "" || l.Next.Art == "" {
		t.Error("no pictures")
	}
	if c := r.get(l.Art); c != 404 { // the show has none, and a frame would give it away
		t.Errorf("picture: %d", c)
	}
}

// The next episode is as loud and fast as this one was left.
func TestScreenKeepsVolumeAndSpeed(t *testing.T) {
	r := queueTest(t)
	r.play(r.eps[0], "")
	r.tv.Turn(0.25, false)
	r.tv.SetSpeed(1.5)
	r.until("the volume", func(v screenPlayView) bool { return v.Volume != nil && v.Volume.Level == 0.25 })
	r.tv.At(300)
	r.until("at 300", func(v screenPlayView) bool { return v.Position >= 300 })
	r.control(`{"action":"next"}`, 200)
	r.onEpisode(1)
	if l := r.last(); l.Volume != 0.25 || l.Speed != 1.5 {
		t.Errorf("volume %v, speed %v", l.Volume, l.Speed)
	}
}

// A shuffle or a playlist goes on in its own order on the TV: at the end, at
// the credits when those are skipped, and with the remote.
func TestScreenOwnOrder(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		for _, id := range r.eps {
			r.segment(id, "credits", 900, 1000)
		}
		movie, _ := r.s.St.Item(r.movie)
		// The second is gone by the time it would play.
		queue := `,"queue":[` + itoa(r.eps[0]) + `,99999,` + itoa(r.eps[1]) + `,` + itoa(r.movie) + `]`
		if v := r.play(r.eps[2], queue+`,"autoplay":true,"autoSkipCredits":true`); v.Next != "S01E01" {
			r.Errorf("first: next is %q", v.Next)
		}
		r.tv.At(901)
		r.onEpisode(0)
		r.tv.At(901)
		if v := r.onEpisode(1); v.Next != movie.Title {
			r.Errorf("third: next is %q", v.Next)
		}
		r.control(`{"action":"next"}`, 200)
		if v := r.until("the movie", func(v screenPlayView) bool { return v.ItemID == r.movie && v.State == "playing" }); v.Next != "" {
			r.Errorf("last: next is %q", v.Next)
		}
		r.tv.Finish()
		eventually(r.T, "the end", func() bool { _, on := playingNow(r.T, r.h, r.token); return !on })
		if n := len(r.tv.Loads()); n != 4 {
			r.Errorf("%d loads", n)
		}
	})
}

// Without credits to skip, the end of a title leads on. The last of a shuffle
// doesn't go on in the order of the show.
func TestScreenOwnOrderEnds(t *testing.T) {
	r := newRemoteTest(t, "fcast")
	r.play(r.eps[1], `,"queue":[`+itoa(r.eps[0])+`],"autoplay":true`)
	r.tv.At(999)
	r.tv.Finish()
	if v := r.onEpisode(0); v.Next != "" {
		t.Errorf("next is %q", v.Next)
	}
	r.tv.At(999)
	r.tv.Finish()
	eventually(t, "the end", func() bool { _, on := playingNow(t, r.h, r.token); return !on })
}

// The remote knows what is left of a shuffle or playlist, to hand it back to
// the browser. Without one it says so, which isn't the same as an empty one.
func TestScreenQueueHandedBack(t *testing.T) {
	r := queueTest(t)
	if v := r.play(r.eps[0], ""); v.Queue != nil {
		t.Errorf("without a queue: %v", v.Queue)
	}
	if v := r.play(r.eps[2], `,"queue":[`+itoa(r.eps[0])+`,`+itoa(r.movie)+`]`); !slices.Equal(v.Queue, []int64{r.eps[0], r.movie}) {
		t.Errorf("queue = %v", v.Queue)
	}
	r.control(`{"action":"next"}`, 200)
	if v := r.onEpisode(0); !slices.Equal(v.Queue, []int64{r.movie}) {
		t.Errorf("after the next: %v", v.Queue)
	}
	r.control(`{"action":"next"}`, 200)
	if v := r.until("the last", func(v screenPlayView) bool { return v.ItemID == r.movie && v.State == "playing" }); v.Queue == nil || len(v.Queue) != 0 {
		t.Errorf("at the end: %v", v.Queue)
	}
}
