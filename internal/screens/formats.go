package screens

import "slices"

// Formats is what a TV's player says it can decode, in FCast's words for
// them. A list it left out is empty.
type Formats struct {
	Video, Audio, Subtitles []string
}

// FCast's names for FFmpeg's codecs, where it has one.
var (
	videoTokens = map[string]string{"h264": "h264", "hevc": "h265", "vp8": "vp8", "vp9": "vp9", "av1": "av1", "theora": "theora"}
	audioTokens = map[string]string{"aac": "aac", "mp3": "mp3", "ac3": "ac3", "eac3": "eac3", "dts": "dts", "flac": "flac",
		"opus": "opus", "vorbis": "vorbis", "wavpack": "wavpack", "pcm_s16le": "pcm", "pcm_s24le": "pcm"}
	subtitleTokens = map[string]string{"subrip": "srt", "srt": "srt", "webvtt": "vtt", "vtt": "vtt", "ass": "ass", "ssa": "ssa",
		"hdmv_pgs_subtitle": "pgs", "dvb_subtitle": "dvb", "dvd_subtitle": "dvd"}
)

// PlaysVideo reports whether the TV may decode codec. When it doesn't say, trying
// is safe: a player reports video it can't show.
func (f Formats) PlaysVideo(codec string) bool {
	t, ok := videoTokens[codec]
	return len(f.Video) == 0 || !ok || slices.Contains(f.Video, t)
}

// PlaysAudio reports whether the TV decodes codec. A player may go on without
// sound and not report it, so a codec missing from its list counts as one it
// can't play.
func (f Formats) PlaysAudio(codec string) bool {
	return len(f.Audio) == 0 || slices.Contains(f.Audio, audioTokens[codec])
}

// ShowsSubtitle reports whether the TV says it shows subtitles of this codec.
func (f Formats) ShowsSubtitle(codec string) bool {
	t, ok := subtitleTokens[codec]
	return ok && slices.Contains(f.Subtitles, t)
}
