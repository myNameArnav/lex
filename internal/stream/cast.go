package stream

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"lex/internal/store"
)

// CastProfile is what a family of Google Cast devices decodes when sent to
// the Default Media Receiver. The receiver can't tell the sender what it
// decodes, so the viewer picks the profile; the default is the baseline
// every Cast device plays.
type CastProfile struct {
	Key   string
	Label string
	// Note says what the profile plays, for the picker.
	Note string
	// MaxHeight is the tallest video the device decodes (its output is
	// 1080p or 4K): taller video is transcoded down.
	MaxHeight int
	// Video lists VideoKey values; Audio lists codecs, decoded on the
	// device (not passthrough, which needs a receiver that takes it).
	Video []string
	Audio []string
}

// castBaseAudio is decoded by every Cast device.
var castBaseAudio = []string{"aac", "mp3"}

// castMaxChannels: a Cast device decodes AAC itself, and not every one can
// then output more than stereo. A Google TV was seen to stop with "audio
// render error" on 5.1 AAC, and the receiver can't say so beforehand.
const castMaxChannels = 2

// CastProfiles are the profiles, from the baseline up. Based on Google's
// Cast media support list: the first Chromecasts decode H.264 to 1080p;
// Ultra and the Chromecast with Google TV (4K) add HEVC and VP9 to 4K, the
// Chromecast with Google TV (HD) adds HEVC, VP9 and AV1 at 1080p; the
// Google TV Streamer adds AV1 at 4K and decodes Dolby Digital (Plus).
var CastProfiles = []CastProfile{
	{Key: "chromecast", Label: "Chromecast", Note: "H.264 to 1080p. Every Cast device", MaxHeight: 1080,
		Video: []string{"h264"}, Audio: castBaseAudio},
	{Key: "uhd", Label: "Chromecast Ultra or with Google TV (4K)", Note: "Adds HEVC and VP9 to 4K", MaxHeight: 2160,
		Video: []string{"h264", "hevc", "hevc10", "vp9", "vp9_10"}, Audio: castBaseAudio},
	{Key: "gtvhd", Label: "Chromecast with Google TV (HD)", Note: "Adds HEVC, VP9 and AV1 to 1080p", MaxHeight: 1080,
		Video: []string{"h264", "hevc", "hevc10", "vp9", "vp9_10", "av1", "av1_10"}, Audio: castBaseAudio},
	{Key: "streamer", Label: "Google TV Streamer", Note: "Adds HEVC, VP9 and AV1 to 4K, and Dolby Digital (Plus)", MaxHeight: 2160,
		Video: []string{"h264", "hevc", "hevc10", "vp9", "vp9_10", "av1", "av1_10"}, Audio: append([]string{"ac3", "eac3"}, castBaseAudio...)},
}

// CastProfileFor returns the profile with this key; "" is the baseline.
func CastProfileFor(key string) (CastProfile, bool) {
	if key == "" {
		return CastProfiles[0], true
	}
	for _, p := range CastProfiles {
		if p.Key == key {
			return p, true
		}
	}
	return CastProfile{}, false
}

// Caps describes the profile as a client's capabilities for Decide, for
// file f. The Default Media Receiver plays MP4 and WebM files as they are
// and everything else as HLS; it draws no PGS and runs none of the
// browser's own conversions. Video taller than the device outputs is
// marked unsupported so it's transcoded down.
func (p CastProfile) Caps(f *store.File) Caps {
	video := map[string]bool{}
	tooTall := false
	if f != nil && f.Info != nil {
		if v := f.Info.Video(); v != nil && (v.Height > p.MaxHeight || v.Width > p.MaxHeight*2) {
			tooTall = true
		}
	}
	if !tooTall {
		for _, k := range p.Video {
			video[k] = true
		}
	}
	audio := map[string]bool{}
	for _, a := range p.Audio {
		audio[a] = true
	}
	// WebM holds only VP8/VP9/AV1 with Vorbis/Opus, which Cast plays natively.
	direct := map[string]bool{"mp4": true}
	if video["vp9"] {
		direct["webm"] = true
		audio["opus"], audio["vorbis"] = true, true
	}
	return Caps{Direct: direct, NativeVideo: video, NativeAudio: audio, Video: video, Audio: audio, MaxChannels: castMaxChannels}
}

// CastRequest turns a plan request into one for this Cast profile: its
// capabilities, HLS for anything that isn't played as it is, and image
// subtitles burned in (the receiver only shows WebVTT).
func (p CastProfile) Request(req PlanRequest, f *store.File) PlanRequest {
	req.Caps = p.Caps(f)
	req.ForceHLS = true
	// "Prefer Direct Play" would send a file the device can't play.
	if req.Mode == "direct" {
		req.Mode = "auto"
	}
	// Played by the receiver: the browser's own conversions don't apply.
	req.SWEncode = false
	return req
}

// CastReason is the reason shown in stats, the dashboard and history for a
// play sent to a Cast device.
func (p CastProfile) Reason() string { return "cast to " + p.Label }

// CastClient names a Cast play's client: the device's name as the sender
// saw it, cleaned up for logs and the dashboard.
func CastClient(device string) string {
	device = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(device))
	if r := []rune(device); len(r) > 40 {
		device = string(r[:40])
	}
	if device == "" {
		return "Chromecast"
	}
	return fmt.Sprintf("Chromecast (%s)", device)
}

// HLSCodecs is the RFC 6381 codecs string of the HLS stream these
// parameters make from f, as Decide works it out for the plan.
func HLSCodecs(cfg store.Config, f *store.File, p Params) string {
	var out []string
	if v := f.Info.Video(); v != nil {
		switch {
		case p.VideoCopy:
			out = append(out, v.CodecString)
		case cfg.VideoEncoder == "h264_v4l2m2m":
			out = append(out, "avc1.640028") // the Pi encoder always signals High@4.0
		default:
			out = append(out, h264CodecString(p.Height))
		}
	}
	if a := f.Info.StreamByIndex(p.Audio); a != nil && a.Type == "audio" {
		if p.AudioCopy && a.CodecString != "" {
			out = append(out, a.CodecString)
		} else {
			out = append(out, "mp4a.40.2")
		}
	}
	return strings.Join(slices.DeleteFunc(out, func(s string) bool { return s == "" }), ",")
}

// MasterPlaylist is a multivariant playlist with the one stream these
// parameters make, at media (the media playlist's URI). Players that can't
// tell the codecs from a media playlist alone need it: Shaka Player, which
// the Cast receiver uses for HLS, would otherwise guess H.264.
func MasterPlaylist(cfg store.Config, f *store.File, p Params, media string) string {
	v := f.Info.Video()
	kbps, w, h := p.Bitrate, 0, 0
	if v != nil {
		w, h = v.Width, v.Height
		if p.VideoCopy {
			kbps = int(f.Info.Bitrate / 1000)
		} else if v.Height > 0 {
			h = min(p.Height, v.Height)
			w = int(float64(v.Width)*float64(h)/float64(v.Height)) &^ 1
		}
	}
	res := ""
	if w > 0 && h > 0 {
		res = fmt.Sprintf(",RESOLUTION=%dx%d", w, h)
	}
	return fmt.Sprintf("#EXTM3U\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS=\"%s\"%s\n%s\n",
		max(kbps, 1)*1000, HLSCodecs(cfg, f, p), res, media)
}
