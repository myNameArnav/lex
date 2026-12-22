package screens_test

import (
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
)

func dial(t *testing.T, kind string, tv *screenstest.TV) (screens.Conn, chan screens.Status) {
	t.Helper()
	ch := make(chan screens.Status, 100)
	c, err := screens.Dial(screens.Device{Kind: kind, Addr: tv.Addr}, func(st screens.Status) { ch <- st })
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

var kinds = map[string]func(testing.TB) *screenstest.TV{screens.Cast: screenstest.NewCast, screens.FCast: screenstest.NewFCast}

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

func TestBusy(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, _ := dial(t, kind, tv)
		if b := c.Busy(); b != "" {
			t.Errorf("idle TV is showing %q", b)
		}
	})
	for kind, want := range map[string]string{screens.Cast: "YouTube", screens.FCast: "another video"} {
		tv := kinds[kind](t)
		tv.App = "YouTube"
		c, _ := dial(t, kind, tv)
		if b := c.Busy(); b != want {
			t.Errorf("%s: %q, want %q", kind, b, want)
		}
	}
}
