package api

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
	"lex/internal/store"
)

// plonkTest is a remoteTest with an FCast v4 TV that says what it plays, and
// files with these tracks after the video.
func plonkTest(t *testing.T, video string, tracks ...store.Stream) *remoteTest {
	r := newRemoteTest(t, fcast4)
	r.tv.CanVideo = []string{"h264", "h265"}
	r.tv.CanAudio = []string{"aac", "ac3", "pcm"}
	r.tv.CanSubs = []string{"srt", "vtt", "ssa", "ass", "pgs"}
	info := &store.MediaInfo{Duration: 1000, Bitrate: 4_000_000, Streams: []store.Stream{
		{Index: 0, Type: "video", Codec: video, Width: 1280, Height: 720, BitDepth: 10, Default: true}}}
	r.tv.AudioTracks, r.tv.SubTracks = 0, -1
	for i, x := range tracks {
		x.Index = i + 1
		info.Streams = append(info.Streams, x)
		if x.Type == "subtitle" {
			r.tv.SubTracks++
		} else if (screens.Formats{Audio: r.tv.CanAudio}).PlaysAudio(x.Codec) {
			r.tv.AudioTracks++
		}
	}
	for _, id := range r.eps {
		files, _ := r.s.St.ItemFiles(id)
		if err := r.s.St.SaveProbe(files[0].ID, info, ""); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func audio(codec, lang string) store.Stream {
	return store.Stream{Type: "audio", Codec: codec, Channels: 2, Language: lang}
}

func subtitle(codec, lang string) store.Stream {
	return store.Stream{Type: "subtitle", Codec: codec, Language: lang, TextSub: codec != "hdmv_pgs_subtitle"}
}

func (r *remoteTest) shows(what string, id int) {
	r.Helper()
	eventually(r.T, what, func() bool { _, _, now := r.tv.Now(); return len(now) == 1 && now[0] == id })
}

func (r *remoteTest) whole(loads int) {
	r.Helper()
	if n := len(r.tv.Loads()); n != loads || !strings.Contains(r.last().URL, "/direct") {
		r.Errorf("%d loads, last %+v; want the whole file as number %d", n, r.last(), loads)
	}
}

// Subtitles the TV can show from the file are chosen there, pictures and
// styled ones too: nothing is converted or sent.
func TestScreenSubtitlesInFile(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "eng"), subtitle("subrip", "eng"), subtitle("hdmv_pgs_subtitle", "eng"), subtitle("ass", "eng"))
	r.play(r.eps[0], `,"x":0`)
	for _, x := range []struct{ index, number int }{{3, 200}, {4, 201}, {2, 0}} {
		r.control(`{"action":"subtitle","value":`+itoa(int64(x.index))+`}`, 200)
		r.shows("track "+itoa(int64(x.index)), x.number)
	}
	r.whole(1)
	if s := r.tv.Subtitles(); len(s) != 0 {
		t.Errorf("sent files: %v", s)
	}
}

// A TV that lists other tracks than the file has can't be told which: the
// picture becomes part of the video.
func TestScreenSubtitlesNotListed(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "eng"), subtitle("hdmv_pgs_subtitle", "eng"), subtitle("hdmv_pgs_subtitle", "fra"))
	r.tv.SubTracks = 3
	r.play(r.eps[0], "")
	r.control(`{"action":"subtitle","value":2}`, 200)
	eventually(t, "burned in", func() bool { return strings.Contains(r.last().URL, "burn=2") })
}

// Sound the TV can't decode would be left out without a word.
func TestScreenAudioFormats(t *testing.T) {
	query := func(r *remoteTest) url.Values { u, _ := url.Parse(r.last().URL); return u.Query() }
	r := plonkTest(t, "h264", audio("dts", "eng"))
	r.play(r.eps[0], "")
	if q := query(r); q.Get("a") != "1" || q.Get("ac") != "0" {
		t.Errorf("loaded %s", r.last().URL)
	}
	// Another track in the same language needs no converting.
	r = plonkTest(t, "h264", audio("truehd", "eng"), audio("ac3", "fra"), audio("ac3", "eng"))
	v := r.play(r.eps[0], "")
	r.whole(1)
	if v.AudioTrack != 3 || r.tv.Audio() != 1 {
		t.Errorf("plays %d, on the TV %d", v.AudioTrack, r.tv.Audio())
	}
	// But it can be asked for, and left again.
	r.control(`{"action":"audio","value":1}`, 200)
	r.until("TrueHD, converted", func(v screenPlayView) bool { return v.AudioTrack == 1 && v.State == "playing" })
	if q := query(r); q.Get("a") != "1" || q.Get("ac") != "0" {
		t.Errorf("loaded %s", r.last().URL)
	}
	r.control(`{"action":"audio","value":2}`, 200)
	r.until("French", func(v screenPlayView) bool { return v.AudioTrack == 2 && v.State == "playing" })
	eventually(t, "French on the TV", func() bool { return r.tv.Audio() == 0 })
	r.whole(3)
}

func TestScreenAudioLanguage(t *testing.T) {
	for _, kind := range []string{screens.FCast, fcast4} {
		t.Run(kind, func(t *testing.T) {
			r := newRemoteTest(t, kind)
			r.tv.AudioTracks = 2
			if v := r.play(r.eps[0], `,"audioLang":"eng"`); v.AudioTrack != 2 {
				t.Errorf("plays track %d", v.AudioTrack)
			}
			if n := len(r.tv.Loads()); n != 1 {
				t.Errorf("%d loads", n)
			}
			if kind == fcast4 {
				eventually(t, "English on the TV", func() bool { return r.tv.Audio() == 1 })
			} else if !strings.Contains(r.last().URL, "a=2") {
				t.Errorf("loaded %s", r.last().URL)
			}
		})
	}
}

// What someone chooses with the TV's own remote counts like a choice here.
func TestScreenChosenOnTV(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "jpn"), audio("aac", "eng"), subtitle("ass", "eng"), subtitle("hdmv_pgs_subtitle", "fra"))
	r.play(r.eps[0], "")
	r.tv.PickAudio(1)
	r.tv.PickSubtitle(200)
	r.until("both", func(v screenPlayView) bool { return v.AudioTrack == 2 && v.Track == 4 })
	r.control(`{"action":"next"}`, 200)
	r.until("the second", func(v screenPlayView) bool {
		return v.ItemID == r.eps[1] && v.State == "playing" && v.AudioTrack == 2 && v.Track == 4
	})
	r.shows("French", 200)
	eventually(t, "English", func() bool { return r.tv.Audio() == 1 })
	r.whole(2)
	r.tv.PickSubtitle(-1)
	r.until("none", func(v screenPlayView) bool { return v.Track == -1 })
}

// A kind of video the TV turned down isn't sent again, unless it has played
// that before.
func TestScreenRemembersVideo(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "eng"))
	refuse := func(l screenstest.Load) string {
		if strings.Contains(l.URL, "/direct") {
			return "no"
		}
		return ""
	}
	r.tv.Refuse = refuse
	limits := func() store.ScreenLimits { return r.s.St.ScreenLimits("tv1") }
	r.play(r.eps[0], "")
	if l := limits(); len(l.Refuses) != 0 {
		t.Errorf("remembered before it played: %+v", l)
	}
	r.tv.At(screenProof + 1)
	eventually(t, "remembered", func() bool { return limits().Refuses["h264_10"] > 0 })
	n := len(r.tv.Loads())
	r.play(r.eps[1], "")
	if got := len(r.tv.Loads()) - n; got != 1 || strings.Contains(r.last().URL, "/direct") {
		t.Errorf("%d loads for the next, last %s", got, r.last().URL)
	}

	r = plonkTest(t, "h264", audio("aac", "eng"))
	r.play(r.eps[0], "")
	r.tv.At(screenProof + 1)
	eventually(t, "that it plays", func() bool { return limits().Plays["h264_10"] > 0 })
	r.tv.Refuse = refuse
	r.play(r.eps[1], "")
	r.tv.At(screenProof + 1)
	r.until("past the proof", func(v screenPlayView) bool { return v.Position > screenProof })
	if l := limits(); len(l.Refuses) != 0 {
		t.Errorf("gave up on it: %+v", l)
	}
}

func TestScreenBlocked(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "eng"))
	r.tv.Blocks = true
	adminRequest(t, r.h, r.token, "POST", "/api/screens/tv1/play", playBody(r.eps[0], ""))
	r.until("the refusal", func(v screenPlayView) bool { return v.State == "failed" && v.Error == "Den didn't allow it" })
}

// The dashboard names the audio track on the TV, not the file's first one.
func TestScreenAudioLabel(t *testing.T) {
	r := plonkTest(t, "h264", audio("truehd", "eng"), audio("ac3", "eng"), audio("aac", "fra"))
	label := func(in, out string) {
		t.Helper()
		eventually(t, out, func() bool {
			l := r.s.Sess.Snapshot()
			return len(l) == 1 && l[0].AudioIn == in && l[0].AudioOut == out
		})
	}
	r.play(r.eps[0], "")
	label("AC3 2ch eng", "AC3 stereo (copy)")
	r.control(`{"action":"audio","value":3}`, 200)
	label("AAC 2ch fra", "AAC stereo (copy)")
	// The label can change before the TV does, whose switch would then undo
	// the choice below.
	eventually(t, "French on the TV", func() bool { return r.tv.Audio() == 1 })
	r.tv.PickAudio(0) // with the TV's own remote
	label("AC3 2ch eng", "AC3 stereo (copy)")
	r.whole(1)
}

// With transcoding off, image subtitles that would have to become part of
// the video are refused with a reason, and never stop what plays.
func TestScreenImageSubsWithoutTranscoding(t *testing.T) {
	for _, kind := range []string{screens.Cast, fcast4} {
		t.Run(kind, func(t *testing.T) {
			r := newRemoteTest(t, kind)
			files, _ := r.s.St.ItemFiles(r.eps[0])
			info := *files[0].Info
			info.Streams = append(slices.Clone(info.Streams), store.Stream{Index: 3, Type: "subtitle", Codec: "hdmv_pgs_subtitle", Language: "eng"})
			for _, id := range r.eps[:2] {
				files, _ := r.s.St.ItemFiles(id)
				if err := r.s.St.SaveProbe(files[0].ID, &info, ""); err != nil {
					t.Fatal(err)
				}
			}
			transcoding := func(on bool) {
				if _, err := r.s.St.UpdateConfig(func(c *store.Config) error { c.EnableTranscode = on; return nil }); err != nil {
					t.Fatal(err)
				}
			}
			if v := r.play(r.eps[0], ""); len(v.Unavailable) != 0 {
				t.Errorf("unavailable with transcoding: %v", v.Unavailable)
			}
			transcoding(false)
			if v := r.play(r.eps[0], ""); !slices.Equal(v.Unavailable, []int{3}) {
				t.Errorf("unavailable = %v", v.Unavailable)
			}
			n := len(r.tv.Loads())
			w := adminRequest(t, r.h, r.token, "POST", "/api/screens/tv1/control", `{"action":"subtitle","value":3}`)
			if w.Code != 502 || !strings.Contains(w.Body.String(), "transcoding is turned off") {
				t.Errorf("choosing them: %d %s", w.Code, w.Body)
			}
			r.never("it was sent again", func() bool { return len(r.tv.Loads()) != n })
			if v, on := playingNow(t, r.h, r.token); !on || v.State != "playing" || v.Track != -1 {
				t.Errorf("afterwards: %+v", v)
			}
			r.control(`{"action":"stop"}`, 200)

			// Asked for from the start, or carried over from the title before.
			if w := adminRequest(t, r.h, r.token, "POST", "/api/screens/tv1/play", `{"itemId":`+itoa(r.eps[0])+`,"subtitle":3}`); w.Code != 200 {
				t.Fatalf("play: %d %s", w.Code, w.Body)
			}
			r.until("playing without them", func(v screenPlayView) bool { return v.State == "playing" && v.Track == -1 })
			transcoding(true)
			n = len(r.tv.Loads())
			r.control(`{"action":"subtitle","value":3}`, 200)
			// The track is named at once, before the TV gets the new stream.
			eventually(t, "the stream with them", func() bool { return len(r.tv.Loads()) > n })
			r.until("burned in", func(v screenPlayView) bool { return v.State == "playing" && v.Track == 3 })
			transcoding(false)
			r.control(`{"action":"next"}`, 200)
			r.until("the next without them", func(v screenPlayView) bool { return v.ItemID == r.eps[1] && v.State == "playing" && v.Track == -1 })
		})
	}
}

// A player that shows them from the file needs no conversion.
func TestScreenShowsImageSubsWithoutTranscoding(t *testing.T) {
	r := plonkTest(t, "h264", audio("aac", "eng"), store.Stream{Type: "subtitle", Codec: "hdmv_pgs_subtitle", Language: "eng"})
	if _, err := r.s.St.UpdateConfig(func(c *store.Config) error { c.EnableTranscode = false; return nil }); err != nil {
		t.Fatal(err)
	}
	if v := r.play(r.eps[0], ""); len(v.Unavailable) != 0 {
		t.Errorf("unavailable = %v", v.Unavailable)
	}
	r.control(`{"action":"subtitle","value":2}`, 200)
	r.until("the subtitles", func(v screenPlayView) bool { return v.Track == 2 && v.State == "playing" })
	r.whole(1)
}
