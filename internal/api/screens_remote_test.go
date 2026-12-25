package api

import (
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
	"lex/internal/store"
)

// remoteTest is a TV and a small show: two episodes of
// season 1 and one of season 2, with Japanese (default) and English audio.
type remoteTest struct {
	*testing.T
	s     *Server
	h     http.Handler
	token string
	tv    *screenstest.TV
	eps   []int64
	movie int64
}

func newRemoteTest(t *testing.T, kind string) *remoteTest {
	s, h, token, movie, tv := screenServer(t, kind)
	r := &remoteTest{T: t, s: s, h: h, token: token, tv: tv, movie: movie, eps: surroundEpisodes(t, s, 3)}
	info := &store.MediaInfo{Duration: 1000, Bitrate: 4_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: "h264", Width: 1280, Height: 720, BitDepth: 8, CodecString: "avc1.640028", Default: true},
		{Index: 1, Type: "audio", Codec: "aac", Channels: 2, CodecString: "mp4a.40.2", Language: "jpn", Default: true},
		{Index: 2, Type: "audio", Codec: "aac", Channels: 2, CodecString: "mp4a.40.2", Language: "eng"},
	}}
	for _, id := range r.eps {
		files, _ := s.St.ItemFiles(id)
		if err := s.St.SaveProbe(files[0].ID, info, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.St.DB().Exec(`UPDATE items SET season=2, episode=1 WHERE id=?`, r.eps[2]); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *remoteTest) segment(id int64, kind string, start, end float64) {
	r.Helper()
	if _, err := r.s.St.DB().Exec(`INSERT INTO segments(item_id,kind,start,end,source) VALUES(?,?,?,?,'audio')`, id, kind, start, end); err != nil {
		r.Fatal(err)
	}
}

func (r *remoteTest) play(id int64, extra string) screenPlayView {
	r.Helper()
	if w := adminRequest(r.T, r.h, r.token, "POST", "/api/screens/tv1/play", playBody(id, extra)); w.Code != 200 {
		r.Fatalf("play: %d %s", w.Code, w.Body)
	}
	return r.until("playing", func(v screenPlayView) bool { return v.ItemID == id && v.State == "playing" })
}

func (r *remoteTest) until(what string, ok func(screenPlayView) bool) (v screenPlayView) {
	r.Helper()
	eventually(r.T, what, func() bool {
		var on bool
		v, on = playingNow(r.T, r.h, r.token)
		return on && ok(v)
	})
	return v
}

func (r *remoteTest) control(body string, code int) {
	r.Helper()
	if w := adminRequest(r.T, r.h, r.token, "POST", "/api/screens/tv1/control", body); w.Code != code {
		r.Errorf("%s: %d %s", body, w.Code, w.Body)
	}
}

// never waits longer than automatic skipping takes.
func (r *remoteTest) never(what string, bad func() bool) {
	r.Helper()
	for end := time.Now().Add(screenSkipCheck * 3 / 2); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if bad() {
			r.Fatalf("%s", what)
		}
	}
}

func (r *remoteTest) last() screenstest.Load { l := r.tv.Loads(); return l[len(l)-1] }

func eachScreen(t *testing.T, f func(*remoteTest)) {
	for _, kind := range []string{screens.Cast, screens.FCast, fcast4} {
		t.Run(kind, func(t *testing.T) { f(newRemoteTest(t, kind)) })
	}
}

func TestScreenPlayNext(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		// Autoplay is off: asking for it is enough.
		if v := r.play(r.eps[0], ""); v.Next != "S01E02" || v.ShowID == 0 {
			r.Errorf("first episode: %+v", v)
		}
		r.tv.At(300)
		r.until("at 300", func(v screenPlayView) bool { return v.Position >= 300 })
		r.control(`{"action":"next"}`, 200)
		v := r.until("the second", func(v screenPlayView) bool { return v.ItemID == r.eps[1] && v.State == "playing" })
		// Over the end of the season.
		if v.Next != "S02E01" {
			r.Errorf("after the second: %q", v.Next)
		}
		u, _ := r.s.St.TokenUser(r.token)
		if it, _ := r.s.St.ItemForUser(r.eps[0], u.ID); it.UserData == nil || it.UserData.Played || it.UserData.Position < 300 {
			r.Errorf("the first was saved as %+v", it.UserData)
		}
		r.control(`{"action":"next"}`, 200)
		if v = r.until("the last", func(v screenPlayView) bool { return v.ItemID == r.eps[2] && v.State == "playing" }); v.Next != "" {
			r.Errorf("after the last: %q", v.Next)
		}
		r.control(`{"action":"next"}`, 502)
		if v, _ = playingNow(r.T, r.h, r.token); v.State != "playing" || len(r.tv.Loads()) != 3 {
			r.Errorf("the last stopped: %+v", v)
		}
	})
}

func TestScreenAudio(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		if v := r.play(r.eps[0], ""); len(v.Audio) != 2 || v.AudioTrack != 1 {
			r.Fatalf("tracks: %+v playing %d", v.Audio, v.AudioTrack)
		}
		track := func() string {
			u, _ := url.Parse(r.last().URL)
			return u.Query().Get("a")
		}
		r.tv.At(300)
		r.until("at 300", func(v screenPlayView) bool { return v.Position >= 300 })
		r.control(`{"action":"pause"}`, 200)
		r.control(`{"action":"audio","value":9}`, 502)
		r.control(`{"action":"audio","value":1}`, 200)
		if len(r.tv.Loads()) != 1 {
			r.Error("the track already playing was loaded again")
		}
		r.control(`{"action":"audio","value":2}`, 200)
		r.until("English, still paused", func(v screenPlayView) bool { return v.AudioTrack == 2 && v.State == "paused" })
		if l := r.last(); l.Start < 300 || l.Start > 305 || track() != "2" || strings.Contains(l.URL, "/direct") {
			r.Errorf("loaded %+v", l)
		}
		if st, _, _ := r.tv.Now(); st != "paused" {
			r.Errorf("the TV is %q", st)
		}
		r.control(`{"action":"resume"}`, 200)
		// The next episode goes on in English.
		r.control(`{"action":"next"}`, 200)
		r.until("the second", func(v screenPlayView) bool {
			return v.ItemID == r.eps[1] && v.State == "playing" && v.AudioTrack == 2
		})
		if track() != "2" {
			r.Errorf("loaded %+v", r.last())
		}
		// The file's own track needs no other stream.
		r.control(`{"action":"audio","value":1}`, 200)
		r.until("Japanese", func(v screenPlayView) bool { return v.AudioTrack == 1 && v.State == "playing" })
		if !strings.Contains(r.last().URL, "/direct") {
			r.Errorf("loaded %+v", r.last())
		}
		if n := r.s.Sess.Active(); n != 1 {
			r.Errorf("%d sessions open", n)
		}
	})
}

// An FCast v4 TV that lists the file's tracks switches between them itself.
func TestScreenAudioInFile(t *testing.T) {
	r := newRemoteTest(t, fcast4)
	r.tv.AudioTracks = 2
	r.play(r.eps[0], "")
	r.control(`{"action":"audio","value":2}`, 200)
	r.until("English", func(v screenPlayView) bool { return v.AudioTrack == 2 && v.State == "playing" })
	eventually(t, "the TV playing English", func() bool { return r.tv.Audio() == 1 })
	if len(r.tv.Loads()) != 1 {
		t.Errorf("loaded again: %+v", r.tv.Loads())
	}
	r.control(`{"action":"next"}`, 200)
	r.until("the second in English", func(v screenPlayView) bool {
		return v.ItemID == r.eps[1] && v.State == "playing" && v.AudioTrack == 2
	})
	eventually(t, "the TV playing English again", func() bool { return r.tv.Audio() == 1 })
	if n := len(r.tv.Loads()); n != 2 || !strings.Contains(r.last().URL, "/direct") {
		t.Errorf("%d loads, last %+v", n, r.last())
	}
}

func TestScreenVolume(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		r.play(r.eps[0], "")
		if d := r.s.screens.plays["tv1"].dev; d.Kind == screens.FCast && d.Key == "" {
			r.control(`{"action":"mute","value":1}`, 502) // back to what?
		}
		r.control(`{"action":"volume","value":0.3}`, 200)
		is := func(level float64, muted bool) {
			r.Helper()
			r.until("the volume", func(v screenPlayView) bool {
				return v.Volume != nil && v.Volume.Level == level && v.Volume.Muted == muted
			})
		}
		is(0.3, false)
		r.control(`{"action":"mute","value":1}`, 200)
		is(0.3, true)
		r.control(`{"action":"mute","value":0}`, 200)
		is(0.3, false)
		eventually(r.T, "the TV at 0.3", func() bool { l, m := r.tv.Volume(); return l == 0.3 && !m })
		r.tv.Turn(0.7, false)
		is(0.7, false)
	})
}

func TestScreenSkips(t *testing.T) {
	r := newRemoteTest(t, screens.Cast)
	if v := r.play(r.eps[0], ""); len(v.Skips) != 0 {
		t.Errorf("skips from nowhere: %+v", v.Skips)
	}
	r.segment(r.eps[0], "intro", 30, 90)
	r.segment(r.eps[0], "credits", 900, 990)
	v := r.play(r.eps[0], "")
	if len(v.Skips) != 2 || v.Skips[0].Kind != "intro" || v.Skips[0].End != 90 || v.Skips[1].Start != 900 {
		t.Errorf("skips = %+v", v.Skips)
	}
}

func TestScreenAutoSkip(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		for _, id := range r.eps {
			r.segment(id, "intro", 30, 90)
			r.segment(id, "credits", 900, 950)
		}
		at := func(pos float64) {
			r.Helper()
			eventually(r.T, "the TV there", func() bool { _, now, _ := r.tv.Now(); return now == pos })
		}
		r.play(r.eps[1], `,"autoplay":true,"autoSkipIntro":true,"autoSkipCredits":true`)
		r.tv.At(31)
		at(90)
		// Going back to it plays it.
		r.control(`{"action":"seek","value":40}`, 200)
		at(40)
		r.tv.At(41)
		r.never("another skip", func() bool { _, now, _ := r.tv.Now(); return now != 41 })
		// The credits lead to the next episode, and after the last one to
		// what follows them.
		r.tv.At(901)
		r.until("the last", func(v screenPlayView) bool { return v.ItemID == r.eps[2] && v.State == "playing" })
		r.tv.At(901)
		at(950)

		// Without autoplay, credits with an episode after them play.
		r.play(r.eps[0], `,"autoSkipCredits":true`)
		r.tv.At(31)
		r.never("the intro skipped", func() bool { _, now, _ := r.tv.Now(); return now != 31 })
		r.tv.At(901)
		r.never("the credits skipped", func() bool { _, now, _ := r.tv.Now(); return now != 901 })
	})
}

// An episode watched before and stopped halfway the second time goes on from
// there.
func TestScreenNextRewatched(t *testing.T) {
	r := newRemoteTest(t, fcast4)
	u, _ := r.s.St.TokenUser(r.token)
	if err := r.s.St.MarkPlayed(u.ID, r.eps[1], true); err != nil {
		t.Fatal(err)
	}
	if err := r.s.St.SaveProgress(u.ID, r.eps[1], 400); err != nil {
		t.Fatal(err)
	}
	r.play(r.eps[0], "")
	r.control(`{"action":"next"}`, 200)
	r.until("the second", func(v screenPlayView) bool { return v.ItemID == r.eps[1] && v.State == "playing" })
	if l := r.last(); l.Start != 400 {
		t.Errorf("started at %v", l.Start)
	}
}

// The browser's player hands over what it plays: paused if it was, and with
// its audio track, which is not the language's first one.
func TestScreenTakesOver(t *testing.T) {
	eachScreen(t, func(r *remoteTest) {
		w := adminRequest(r.T, r.h, r.token, "POST", "/api/screens/tv1/play", playBody(r.eps[0], `,"start":120,"paused":true,"audio":2,"audioLang":"jpn"`))
		if w.Code != 200 {
			r.Fatalf("play: %d %s", w.Code, w.Body)
		}
		r.until("paused", func(v screenPlayView) bool { return v.State == "paused" })
		if st, _, _ := r.tv.Now(); st != "paused" || math.Abs(r.last().Start-120) > 1 {
			r.Errorf("the TV is %s, started at %v", st, r.last().Start)
		}
		if v, _ := playingNow(r.T, r.h, r.token); v.AudioTrack != 2 {
			r.Errorf("plays track %d", v.AudioTrack)
		}
		// The next episode plays, and isn't tied to the track's number.
		r.control(`{"action":"next"}`, 200)
		r.until("the second", func(v screenPlayView) bool { return v.ItemID == r.eps[1] && v.State == "playing" })
	})
}

// A TV found before is played on without searching the network again.
func TestScreenKnownWithoutSearch(t *testing.T) {
	r := newRemoteTest(t, fcast4)
	at := time.Now().Add(-time.Hour)
	r.s.screens.mu.Lock()
	r.s.screens.foundAt = at
	r.s.screens.mu.Unlock()
	r.play(r.eps[0], "")
	r.s.screens.mu.Lock()
	defer r.s.screens.mu.Unlock()
	if !r.s.screens.foundAt.Equal(at) {
		t.Error("it searched")
	}
}
