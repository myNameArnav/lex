package stream

import (
	"strings"
	"testing"

	"lex/internal/store"
)

func TestCastProfileFor(t *testing.T) {
	if p, ok := CastProfileFor(""); !ok || p.Key != "chromecast" {
		t.Fatalf("empty key should be the baseline, got %+v %v", p, ok)
	}
	for _, p := range CastProfiles {
		if got, ok := CastProfileFor(p.Key); !ok || got.Key != p.Key {
			t.Errorf("%s: not found", p.Key)
		}
	}
	if _, ok := CastProfileFor("nope"); ok {
		t.Error("unknown profile accepted")
	}
}

// What each profile does with common files: H.264/AAC plays everywhere,
// HEVC/AV1/E-AC-3 only on the devices that decode them, and anything else
// goes through HLS (never MSE, which the receiver doesn't run).
func TestCastDecide(t *testing.T) {
	cfg := store.DefaultConfig()
	h264 := store.Stream{Index: 0, Codec: "h264", BitDepth: 8, Width: 1920, Height: 1080, CodecString: "avc1.640028"}
	hevc4k := store.Stream{Index: 0, Codec: "hevc", BitDepth: 10, Width: 3840, Height: 2160, CodecString: "hvc1.2.4.L153.B0", HDR: "HDR10"}
	hevc := store.Stream{Index: 0, Codec: "hevc", BitDepth: 8, Width: 1920, Height: 1080, CodecString: "hvc1.1.6.L120.90"}
	av1 := store.Stream{Index: 0, Codec: "av1", BitDepth: 10, Width: 1920, Height: 1080, CodecString: "av01.0.08M.10"}
	aac := store.Stream{Index: 1, Codec: "aac", Channels: 2, Default: true, CodecString: "mp4a.40.2"}
	eac3 := store.Stream{Index: 1, Codec: "eac3", Channels: 6, Default: true, CodecString: "ec-3"}

	cases := []struct {
		name, profile string
		f             *store.File
		hlsCopy       bool
		method        string
		hls           bool
		vcopy, acopy  bool
		reason        string
	}{
		{"mp4 h264 aac plays as is", "chromecast", file("/m/a.mp4", h264, aac), false, "direct", false, true, true, ""},
		{"mkv h264 remuxed to HLS", "chromecast", file("/m/a.mkv", h264, aac), true, "remux", true, true, true, "container mkv"},
		{"hevc transcoded on baseline", "chromecast", file("/m/a.mkv", hevc, aac), true, "transcode", true, false, true, "video codec hevc"},
		{"hevc copied on Ultra", "uhd", file("/m/a.mkv", hevc, aac), true, "remux", true, true, true, ""},
		{"4K hevc direct on Ultra", "uhd", file("/m/a.mp4", hevc4k, aac), false, "direct", false, true, true, ""},
		{"4K hevc transcoded on HD device", "gtvhd", file("/m/a.mkv", hevc4k, aac), true, "transcode", true, false, true, "video codec hevc10"},
		{"av1 transcoded on Ultra", "uhd", file("/m/a.mkv", av1, aac), true, "transcode", true, false, true, "av1_10"},
		{"av1 copied on Google TV HD", "gtvhd", file("/m/a.mkv", av1, aac), true, "remux", true, true, true, ""},
		{"eac3 converted on baseline", "chromecast", file("/m/a.mkv", h264, eac3), true, "remux", true, true, false, "audio codec eac3"},
		{"eac3 copied on Streamer", "streamer", file("/m/a.mkv", h264, eac3), true, "remux", true, true, true, ""},
		{"mp4 eac3 direct on Streamer", "streamer", file("/m/a.mp4", h264, eac3), false, "direct", false, true, true, ""},
	}
	for _, c := range cases {
		prof, ok := CastProfileFor(c.profile)
		if !ok {
			t.Fatalf("%s: no profile %s", c.name, c.profile)
		}
		req := prof.Request(PlanRequest{Audio: -1, Subtitle: -1, Mode: "auto", Caps: chrome}, c.f)
		req.HLSCopy = c.hlsCopy
		p, err := Decide(cfg, c.f, req, false)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.Method != c.method || p.HLS != c.hls || p.VideoCopy != c.vcopy || p.AudioCopy != c.acopy {
			t.Errorf("%s: got %s hls=%v vcopy=%v acopy=%v (%v)", c.name, p.Method, p.HLS, p.VideoCopy, p.AudioCopy, p.Reasons)
		}
		if p.ClientAudio != nil || p.ClientRemux || p.DrawSubs != "" {
			t.Errorf("%s: plan uses browser-side work the receiver can't do: %+v", c.name, p)
		}
		if c.reason != "" && !strings.Contains(strings.Join(p.Reasons, ";"), c.reason) {
			t.Errorf("%s: reasons %v missing %q", c.name, p.Reasons, c.reason)
		}
	}
}

// The browser's settings must not leak into a Cast plan: "Prefer Direct
// Play" would send an MKV the receiver can't open, and PGS drawn in the
// browser wouldn't reach the TV.
func TestCastRequestOverridesBrowser(t *testing.T) {
	cfg := store.DefaultConfig()
	h264 := store.Stream{Index: 0, Codec: "h264", BitDepth: 8, Width: 1920, Height: 1080, CodecString: "avc1.640028"}
	aac := store.Stream{Index: 1, Codec: "aac", Channels: 2, Default: true, CodecString: "mp4a.40.2"}
	f := file("/m/a.mkv", h264, aac)
	f.Info.Streams = append(f.Info.Streams, store.Stream{Index: 2, Type: "subtitle", Codec: "hdmv_pgs_subtitle"})
	caps := chrome
	caps.PGS = true
	caps.ClientRemux = []string{"mkv"}
	prof, _ := CastProfileFor("chromecast")
	req := prof.Request(PlanRequest{Audio: -1, Subtitle: 2, Mode: "direct", Caps: caps, SWEncode: true}, f)
	req.HLSCopy = true
	p, err := Decide(cfg, f, req, false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Method == "direct" || !p.HLS || !p.BurnSubs || p.DrawSubs != "" {
		t.Errorf("got %s hls=%v burn=%v draw=%q", p.Method, p.HLS, p.BurnSubs, p.DrawSubs)
	}
}

// Some Cast receivers stop with an error on AAC with more than two channels,
// so it's sent in stereo even when the server is set to 5.1. Dolby Digital
// (Plus) stays in surround on the devices that take it.
func TestCastStereo(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.AudioChannels = 6
	h264 := store.Stream{Index: 0, Codec: "h264", BitDepth: 8, Width: 1920, Height: 1080, CodecString: "avc1.640028"}
	aac51 := store.Stream{Index: 1, Codec: "aac", Channels: 6, Default: true, CodecString: "mp4a.40.2"}
	eac3 := store.Stream{Index: 1, Codec: "eac3", Channels: 6, Default: true, CodecString: "ec-3"}
	for _, c := range []struct {
		name, profile string
		audio         store.Stream
		copy          bool
		ch            string
		reason        string
	}{
		{"eac3 converted", "chromecast", eac3, false, "ch=2", "audio codec eac3"},
		{"5.1 aac converted", "uhd", aac51, false, "ch=2", "5.1 audio not supported"},
		{"eac3 copied on Streamer", "streamer", eac3, true, "", ""},
	} {
		f := file("/m/a.mkv", h264, c.audio)
		prof, _ := CastProfileFor(c.profile)
		req := prof.Request(PlanRequest{Audio: -1, Subtitle: -1, Caps: chrome}, f)
		req.HLSCopy = true
		p, err := Decide(cfg, f, req, false)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.Method != "remux" || p.AudioCopy != c.copy || !strings.Contains(p.URL, c.ch) || !strings.Contains(strings.Join(p.Reasons, ";"), c.reason) {
			t.Errorf("%s: %s copy=%v %s %v", c.name, p.Method, p.AudioCopy, p.URL, p.Reasons)
		}
	}
	// An MP4 plays as it is first; the retry after an error is in stereo.
	mp4 := file("/m/a.mp4", h264, aac51)
	prof, _ := CastProfileFor("chromecast")
	for mode, want := range map[string]string{"auto": "direct", "transcode": "transcode"} {
		p, err := Decide(cfg, mp4, prof.Request(PlanRequest{Audio: -1, Subtitle: -1, Mode: mode, Caps: chrome}, mp4), false)
		if err != nil || p.Method != want || (want == "transcode" && (p.AudioCopy || !strings.Contains(p.URL, "ch=2"))) {
			t.Errorf("mp4 %s: %+v %v", mode, p, err)
		}
	}
	// A browser still gets the server's 5.1.
	f := file("/m/a.mkv", h264, eac3)
	p, err := Decide(cfg, f, PlanRequest{Audio: -1, Subtitle: -1, Caps: chrome}, false)
	if err != nil || !strings.Contains(p.URL, "ch=6") {
		t.Errorf("browser: %+v %v", p, err)
	}
}

func TestCastClient(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "Chromecast",
		"  Living Room TV ":      "Chromecast (Living Room TV)",
		"Bad\nname\x00":          "Chromecast (Badname)",
		strings.Repeat("x", 100): "Chromecast (" + strings.Repeat("x", 40) + ")",
	} {
		if got := CastClient(in); got != want {
			t.Errorf("CastClient(%q) = %q, want %q", in, got, want)
		}
	}
}

// The master playlist names the stream's codecs, so the receiver's player
// (Shaka) needn't guess them from the media playlist.
func TestMasterPlaylist(t *testing.T) {
	cfg := store.DefaultConfig()
	hevc := store.Stream{Index: 0, Codec: "hevc", BitDepth: 8, Width: 1920, Height: 1080, CodecString: "hvc1.1.6.L120.90"}
	eac3 := store.Stream{Index: 1, Codec: "eac3", Channels: 6, Default: true, CodecString: "ec-3"}
	f := file("/m/a.mkv", hevc, eac3)
	for _, c := range []struct {
		name string
		p    Params
		want []string
	}{
		{"copy", Params{VideoCopy: true, AudioCopy: true, Audio: 1}, []string{`CODECS="hvc1.1.6.L120.90,ec-3"`, "RESOLUTION=1920x1080", "BANDWIDTH=8000000"}},
		{"transcode 720p, AAC", Params{Audio: 1, Height: 720, Bitrate: 4000}, []string{`CODECS="avc1.64001F,mp4a.40.2"`, "RESOLUTION=1280x720", "BANDWIDTH=4000000"}},
		{"no audio", Params{VideoCopy: true, Audio: -1}, []string{`CODECS="hvc1.1.6.L120.90"`}},
	} {
		got := MasterPlaylist(cfg, f, c.p, "index.m3u8?sid=s&k=x")
		if !strings.HasPrefix(got, "#EXTM3U\n") || !strings.HasSuffix(got, "\nindex.m3u8?sid=s&k=x\n") {
			t.Errorf("%s: %q", c.name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing %s", c.name, got, w)
			}
		}
	}
}
