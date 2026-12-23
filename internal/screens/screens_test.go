package screens_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
)

const fcast4 = "fcast4" // screens.FCast with a key

func device(kind string, tv *screenstest.TV) screens.Device {
	if kind == fcast4 {
		kind = screens.FCast
	}
	return screens.Device{Kind: kind, Addr: tv.Addr, Key: tv.Key}
}

func dial(t *testing.T, kind string, tv *screenstest.TV) (screens.Conn, chan screens.Status) {
	t.Helper()
	ch := make(chan screens.Status, 100)
	c, err := screens.Dial(device(kind, tv), func(st screens.Status) { ch <- st })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, ch
}

// until waits for a report of state.
func until(t *testing.T, ch chan screens.Status, state screens.State) screens.Status {
	t.Helper()
	end := time.After(5 * time.Second)
	for {
		select {
		case st := <-ch:
			if st.State == state {
				return st
			}
			if st.State.Final() {
				t.Fatalf("got %+v, want %s", st, state)
			}
		case <-end:
			t.Fatalf("no %s", state)
		}
	}
}

var kinds = map[string]func(testing.TB) *screenstest.TV{screens.Cast: screenstest.NewCast, screens.FCast: screenstest.NewFCast, fcast4: screenstest.NewFCast4}

func each(t *testing.T, f func(t *testing.T, kind string, tv *screenstest.TV)) {
	for kind, start := range kinds {
		t.Run(kind, func(t *testing.T) { t.Parallel(); f(t, kind, start(t)) })
	}
}

func TestPlayAndControl(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, ch := dial(t, kind, tv)
		if c.Pause() == nil {
			t.Error("pause worked before anything was loaded")
		}
		if err := c.Load(screens.Media{URL: "http://lex.test/a", Mime: "video/mp4", Title: "A", Start: 30, Duration: 100}); err != nil {
			t.Fatal(err)
		}
		if st := until(t, ch, screens.Playing); st.Position != 30 {
			t.Errorf("started at %v", st.Position)
		}
		if l := tv.Loads(); len(l) != 1 || l[0].URL != "http://lex.test/a" || l[0].Title != "A" || l[0].Start != 30 {
			t.Errorf("loads = %+v", l)
		}
		if err := c.Pause(); err != nil {
			t.Error(err)
		}
		until(t, ch, screens.Paused)
		if err := c.Seek(70); err != nil {
			t.Error(err)
		}
		if st := until(t, ch, screens.Paused); st.Position != 70 {
			t.Errorf("after the seek at %v", st.Position)
		}
		if err := c.Resume(); err != nil {
			t.Error(err)
		}
		until(t, ch, screens.Playing)
		tv.At(99)
		tv.Finish()
		if st := until(t, ch, screens.Ended); st.Position != 99 {
			t.Errorf("ended at %v", st.Position)
		}
	})
}

// One report ends a video, whatever the TV sends around it, and the next
// video isn't mistaken for the last one.
func TestReplaceAndFail(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, ch := dial(t, kind, tv)
		for _, u := range []string{"a", "b"} {
			if err := c.Load(screens.Media{URL: u, Duration: 1000}); err != nil {
				t.Fatal(err)
			}
			until(t, ch, screens.Playing)
		}
		tv.At(50)
		until(t, ch, screens.Playing)
		tv.Fail()
		if st := until(t, ch, screens.Failed); st.Reason == "" {
			t.Error("no reason")
		}
		time.Sleep(50 * time.Millisecond)
		for len(ch) > 0 {
			if st := <-ch; st.State.Final() {
				t.Errorf("another end: %+v", st)
			}
		}
		tv.Refuse = func(screenstest.Load) string { return "no decoder" }
		if err := c.Load(screens.Media{URL: "c"}); err == nil {
			t.Error("a refused load succeeded")
		}
	})
}

func TestClosedOnTV(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, ch := dial(t, kind, tv)
		if err := c.Load(screens.Media{URL: "a", Duration: 1000}); err != nil {
			t.Fatal(err)
		}
		until(t, ch, screens.Playing)
		tv.Close()
		until(t, ch, screens.Closed)
	})
}

func TestRejoin(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, ch := dial(t, kind, tv)
		if err := c.Load(screens.Media{URL: "a", Duration: 1000}); err != nil {
			t.Fatal(err)
		}
		until(t, ch, screens.Playing)
		tv.Drop()
		until(t, ch, screens.Lost)
		c2, ch2 := dial(t, kind, tv)
		if err := c2.Rejoin(c); err != nil {
			t.Fatal(err)
		}
		if err := c2.Pause(); err != nil {
			t.Fatal(err)
		}
		until(t, ch2, screens.Paused)
		if len(tv.Loads()) != 1 {
			t.Error("the video was loaded again")
		}
	})
}

// A TV went on to the next title while the connection was down.
func TestRejoinAdvanced(t *testing.T) {
	tv := screenstest.NewFCast4(t)
	c, ch := dial(t, fcast4, tv)
	if err := c.Load(screens.Media{URL: "a", Duration: 1000, Next: &screens.Next{URL: "b"}, Autoplay: true}); err != nil {
		t.Fatal(err)
	}
	until(t, ch, screens.Playing)
	tv.Drop()
	until(t, ch, screens.Lost)
	tv.Greet = "b"
	c2, ch2 := dial(t, fcast4, tv)
	if err := c2.Rejoin(c); err != nil {
		t.Fatal(err)
	}
	until(t, ch2, screens.Advanced)
}

func TestBusy(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, _ := dial(t, kind, tv)
		if b := c.Busy(); b != "" {
			t.Errorf("idle TV is showing %q", b)
		}
	})
	for kind, want := range map[string]string{screens.Cast: "YouTube", screens.FCast: "another video", fcast4: "another video"} {
		tv := kinds[kind](t)
		tv.App = "YouTube"
		c, _ := dial(t, kind, tv)
		if b := c.Busy(); b != want {
			t.Errorf("%s: %q, want %q", kind, b, want)
		}
	}
}

func TestFCast4Key(t *testing.T) {
	t.Parallel()
	tv, other := screenstest.NewFCast4(t), screenstest.NewFCast4(t)
	d := device(fcast4, tv)
	d.Key = other.Key
	if c, err := screens.Dial(d, func(screens.Status) {}); err == nil {
		c.Close()
		t.Error("connected to a TV with another key")
	}
	// A TV that announced v4 isn't talked to in the clear.
	d = device(screens.FCast, screenstest.NewFCast(t))
	d.Key = tv.Key
	if c, err := screens.Dial(d, func(screens.Status) {}); err == nil {
		c.Close()
		t.Error("went back to v3")
	}
}

func TestFCast4Allow(t *testing.T) {
	t.Parallel()
	tv := screenstest.NewFCast4(t)
	tv.Ask = make(chan bool)
	for _, allow := range []bool{true, false} {
		c, ch := dial(t, fcast4, tv)
		res := make(chan error, 1)
		go func() { res <- c.Load(screens.Media{URL: "a"}) }()
		until(t, ch, screens.Waiting)
		tv.Ask <- allow
		if err := <-res; allow && err != nil || !allow && !errors.Is(err, screens.ErrNotAllowed) {
			t.Errorf("allowed %v: %v", allow, err)
		}
		c.Close()
	}
}

func TestFCast4Subtitles(t *testing.T) {
	t.Parallel()
	tv := screenstest.NewFCast4(t)
	c, ch := dial(t, fcast4, tv)
	if !c.Subtitles() {
		t.Fatal("no subtitles")
	}
	shows := func(what string, files int, want ...int) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			_, _, got := tv.Now()
			if slices.Equal(got, want) && len(tv.Subtitles()) == files {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s: shows %v with %d files, want %v with %d", what, got, len(tv.Subtitles()), want, files)
			}
		}
	}
	m := screens.Media{URL: "a", Duration: 100, Tracks: []screens.Track{{ID: 1, URL: "one", Name: "English"}, {ID: 4, URL: "two", Name: "English"}}}
	if err := c.Load(m); err != nil {
		t.Fatal(err)
	}
	until(t, ch, screens.Playing)
	shows("the file's own is turned off", 0)
	for _, x := range []struct{ id, files, want int }{{4, 1, 1}, {1, 2, 2}, {4, 2, 1}} {
		if err := c.SetTrack(x.id); err != nil {
			t.Fatal(err)
		}
		shows("track "+strconv.Itoa(x.id), x.files, x.want)
		// The list of tracks comes just before.
		time.Sleep(50 * time.Millisecond)
	}
	if err := c.SetTrack(9); err == nil {
		t.Error("showed a track that isn't there")
	}
}
