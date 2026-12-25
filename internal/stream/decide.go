// Package stream decides how a file should be delivered to a client and runs
// the ffmpeg jobs that remux/transcode it.
package stream

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"lex/internal/store"
)

// Caps is what the browser reported it can decode.
type Caps struct {
	MSE         bool            `json:"mse"`
	Direct      map[string]bool `json:"direct"`      // containers playable natively
	Video       map[string]bool `json:"video"`       // MSE (fMP4) video support
	NativeVideo map[string]bool `json:"nativeVideo"` // <video src> support
	Audio       map[string]bool `json:"audio"`       // MSE (fMP4) audio support
	NativeAudio map[string]bool `json:"nativeAudio"`
	// MaxChannels is the most channels of audio the client can decode and
	// output, other than Dolby Digital (Plus); 0 is no limit. Browsers mix
	// down what they can't output, but some Cast devices stop with an error.
	MaxChannels int `json:"-"`
	// ClientAudio lists the audio codecs the player can convert itself
	// (WebAssembly), so the server copies them instead of transcoding.
	ClientAudio []string `json:"clientAudio"`
	// ClientRemux lists the containers the player can remux to fragmented
	// MP4 itself (WebAssembly), reading the file with range requests.
	ClientRemux []string `json:"clientRemux"`
	// PGS: the player can draw PGS subtitles over the video itself (from
	// the track copied out as .sup), so they needn't be burned in.
	PGS bool `json:"pgs"`
}

type PlanRequest struct {
	FileID     int64  `json:"fileId"`
	Audio      int    `json:"audio"`      // stream index, -1 = auto
	Subtitle   int    `json:"subtitle"`   // stream index, -1 = none
	Mode       string `json:"mode"`       // auto | direct | remux | transcode
	MaxBitrate int    `json:"maxBitrate"` // kbps, 0 = original
	AudioLang  string `json:"audioLang"`
	SWEncode   bool   `json:"swEncode"` // force the software encoder (fallback)
	ForceHLS   bool   `json:"forceHls"` // HLS instead of MSE (AirPlay, testing)
	// VoiceBoost: when the server downmixes surround audio to stereo, lift
	// the centre (dialogue) channel (see VoiceDownmix).
	VoiceBoost bool    `json:"voiceBoost"`
	Caps       Caps    `json:"caps"`
	SessionID  string  `json:"sessionId"`
	Start      float64 `json:"start"`
	// HLSCopy is set by the server: HLS can copy this file's video (it
	// knows the keyframe times to cut at; see HLS.CanCopy).
	HLSCopy bool `json:"-"`
}

type Plan struct {
	Method    string   `json:"method"` // direct | remux | transcode
	URL       string   `json:"url"`
	Mime      string   `json:"mime,omitempty"`
	Reasons   []string `json:"reasons"`
	VideoCopy bool     `json:"videoCopy"`
	AudioCopy bool     `json:"audioCopy"`
	VideoOut  string   `json:"videoOut"`
	AudioOut  string   `json:"audioOut"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Bitrate   int      `json:"bitrate"` // kbps (target or source)
	Audio     int      `json:"audio"`
	Subtitle  int      `json:"subtitle"`
	BurnSubs  bool     `json:"burnSubs"`
	// DrawSubs is "pgs" when the player draws the image subtitles itself.
	DrawSubs  string  `json:"drawSubs,omitempty"`
	Duration  float64 `json:"duration"`
	StartTime float64 `json:"startTime"`
	SessionID string  `json:"sessionId"`
	Remote    bool    `json:"remote"`
	LimitKbps int     `json:"limitKbps"`
	HLS       bool    `json:"hls"`
	// Segments is the HLS segment format (ts or m4s), which a Cast
	// receiver must be told; set for Cast plans.
	Segments string `json:"segments,omitempty"`
	// Surround is set when the client has to decode more than two channels
	// of audio itself: a TV that fails is tried again in stereo.
	Surround bool `json:"surround,omitempty"`
	// ClientAudio is set when the stream carries audio the player must
	// convert to AAC itself; it describes the AAC it should produce.
	ClientAudio *ClientAudio `json:"clientAudio,omitempty"`
	// ClientRemux is set when the player remuxes the original file itself
	// (URL is then the Direct Play URL it reads ranges of), with fragments
	// of at least FragmentMs, as the server's remux would write them.
	ClientRemux bool `json:"clientRemux,omitempty"`
	FragmentMs  int  `json:"fragmentMs,omitempty"`
}

// The codecs the player's remuxer copies (scripts/build-remux-wasm.sh).
var (
	clientRemuxVideo = map[string]bool{"h264": true, "hevc": true, "av1": true, "vp9": true}
	clientRemuxAudio = map[string]bool{"aac": true, "ac3": true, "eac3": true, "flac": true, "opus": true, "mp3": true}
)

type ClientAudio struct {
	Codec    string `json:"codec"`
	Channels int    `json:"channels"`
	Bitrate  int    `json:"bitrate"` // kbps
}

// Params are the ffmpeg job parameters, carried in the stream URL.
type Params struct {
	FileID    int64
	SessionID string
	VideoCopy bool
	AudioCopy bool
	Audio     int // stream index, -1 = no audio
	Burn      int // subtitle stream index to burn in, -1 = none
	Bitrate   int // kbps video target when transcoding
	Height    int // max output height when transcoding
	Channels  int
	Start     float64
	SW        bool   // force software encoding (client fallback)
	Voice     bool   // centre-weighted stereo downmix (VoiceDownmix)
	HW        bool   // use hardware decoding (set by the server, not the URL)
	Input     string // path to read (SSD cache copy or original)
	UserID    int64  // who plays it, for the remux cap (not from the URL)
	// Silence: the audio track has ended before Start, so send silence for
	// it (see silenceInput). Not part of a plan's URL: streamFile
	// sets it, or the player (silence=1) after a stream without audio.
	Silence bool
}

func (p Params) Query() url.Values {
	q := url.Values{}
	q.Set("sid", p.SessionID)
	q.Set("vc", b01(p.VideoCopy))
	q.Set("ac", b01(p.AudioCopy))
	q.Set("a", strconv.Itoa(p.Audio))
	q.Set("burn", strconv.Itoa(p.Burn))
	q.Set("br", strconv.Itoa(p.Bitrate))
	q.Set("h", strconv.Itoa(p.Height))
	q.Set("ch", strconv.Itoa(p.Channels))
	if p.SW {
		q.Set("sw", "1")
	}
	if p.Voice {
		q.Set("vb", "1")
	}
	return q
}

func b01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func ParseParams(fileID int64, q url.Values) Params {
	atoi := func(k string, d int) int {
		if v, err := strconv.Atoi(q.Get(k)); err == nil {
			return v
		}
		return d
	}
	start, _ := strconv.ParseFloat(q.Get("t"), 64)
	if !(start > 0) || math.IsInf(start, 0) { // NaN too
		start = 0
	}
	return Params{
		FileID: fileID, SessionID: q.Get("sid"), VideoCopy: q.Get("vc") == "1", AudioCopy: q.Get("ac") == "1",
		Audio: atoi("a", -1), Burn: atoi("burn", -1), Bitrate: atoi("br", 4000), Height: atoi("h", 720), Channels: atoi("ch", 2), Start: start,
		SW: q.Get("sw") == "1", Voice: q.Get("vb") == "1",
		Silence: q.Get("silence") == "1",
	}
}

// MaxTranscodeKbps is the highest bitrate a media route will encode at (the
// top of the quality menu).
const MaxTranscodeKbps = 40000

// LimitParams applies the admin's playback limits to parameters taken from a
// media URL, the same limits Decide applies when it makes the plan, so a
// client calling the routes directly can't ask for more: the transcode
// height is capped at Max transcode height and the source's own height, the
// bitrate at MaxTranscodeKbps, and for remote clients at the remote limit,
// with video copy refused when the source is over that limit.
func LimitParams(p *Params, cfg store.Config, info *store.MediaInfo, remote bool) {
	if p.Bitrate <= 0 {
		p.Bitrate = 4000
	}
	p.Bitrate = min(p.Bitrate, MaxTranscodeKbps)
	if remote && cfg.RemoteMaxBitrate > 0 {
		p.Bitrate = min(p.Bitrate, cfg.RemoteMaxBitrate)
		if remuxOverRemoteLimit(cfg, info, p) {
			p.VideoCopy = false
		}
	}
	maxH := cfg.MaxTranscodeHeight
	if info != nil {
		if v := info.Video(); v != nil && v.Height > 0 && (maxH <= 0 || v.Height < maxH) {
			maxH = v.Height
		}
	}
	if maxH > 0 && (p.Height <= 0 || p.Height > maxH) {
		p.Height = maxH
	}
	p.Height -= p.Height % 2
}

// OverRemoteLimit reports whether serving this file untouched to a remote
// client would exceed the admin's remote bitrate limit.
func OverRemoteLimit(cfg store.Config, info *store.MediaInfo, remote bool) bool {
	return remote && info != nil && overLimit(int(info.Bitrate/1000), cfg.RemoteMaxBitrate)
}

// remuxOverRemoteLimit is OverRemoteLimit for a stream that copies the video
// and sends only the audio track p picks.
func remuxOverRemoteLimit(cfg store.Config, info *store.MediaInfo, p *Params) bool {
	if info == nil || info.Video() == nil {
		return false
	}
	audioKbps := 0
	if a := info.StreamByIndex(p.Audio); a != nil && a.Type == "audio" {
		audioKbps = int(a.Bitrate / 1000)
		if !p.AudioCopy {
			audioKbps = AudioBitrate(cfg, cmp.Or(p.Channels, 2))
		}
	}
	return overLimit(CopyKbps(info, info.Video(), audioKbps), cfg.RemoteMaxBitrate)
}

// VideoKey buckets a video stream into a capability key.
func VideoKey(s *store.Stream) string {
	switch s.Codec {
	case "h264":
		if s.BitDepth > 8 {
			return "h264_10"
		}
		return "h264"
	case "hevc":
		if s.DVProfile == 5 || (s.DVProfile > 0 && s.DVCompat == 0 && s.DVProfile != 8) {
			return "dv5"
		}
		if s.BitDepth > 8 {
			return "hevc10"
		}
		return "hevc"
	case "av1":
		if s.BitDepth > 8 {
			return "av1_10"
		}
		return "av1"
	case "vp9":
		if s.BitDepth > 8 {
			return "vp9_10"
		}
		return "vp9"
	case "vp8":
		return "vp8"
	}
	return s.Codec
}

// ContainerKey maps a file to a container capability key.
func ContainerKey(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return "mp4"
	case ".webm":
		return "webm"
	case ".mkv":
		return "mkv"
	}
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}

// PickAudio chooses the audio stream: explicit request (its index, or -1),
// preferred language, default flag, then first. nil without any.
func PickAudio(info *store.MediaInfo, index int, lang string) *store.Stream {
	auds := info.Audio()
	if len(auds) == 0 {
		return nil
	}
	if index >= 0 {
		for i := range auds {
			if auds[i].Index == index {
				return &auds[i]
			}
		}
	}
	if lang != "" {
		for i := range auds {
			if auds[i].Language == lang {
				return &auds[i]
			}
		}
	}
	for i := range auds {
		if auds[i].Default {
			return &auds[i]
		}
	}
	return &auds[0]
}

// DefaultAudio is what a browser would play natively.
func DefaultAudio(info *store.MediaInfo) *store.Stream {
	auds := info.Audio()
	for i := range auds {
		if auds[i].Default {
			return &auds[i]
		}
	}
	if len(auds) > 0 {
		return &auds[0]
	}
	return nil
}

// maxKbpsForHeight is the most an "Original" quality H.264 transcode
// spends at an output height.
func maxKbpsForHeight(h int) int {
	switch {
	case h <= 480:
		return 3000
	case h <= 720:
		return 6000
	case h <= 1080:
		return 12000
	}
	return 20000
}

// overLimit reports whether kbps is over a bitrate limit (0 = none). Bitrates
// from file metadata are averages, so the limit gets 10% headroom: a file a
// few percent over is not worth a full transcode.
func overLimit(kbps, limit int) bool {
	return limit > 0 && kbps*10 > limit*11
}

// CopyKbps estimates the bitrate of a stream that copies video v and sends
// audio at audioKbps: v's own bitrate when the file records it, otherwise the
// file's less the other streams it records (unlisted ones stay counted).
func CopyKbps(info *store.MediaInfo, v *store.Stream, audioKbps int) int {
	vb := v.Bitrate
	if vb <= 0 {
		vb = info.Bitrate
		for _, s := range info.Streams {
			if s.Index != v.Index && !s.External {
				vb -= s.Bitrate
			}
		}
	}
	return max(int(vb/1000), 0) + audioKbps
}

func heightForBitrate(kbps int) int {
	switch {
	case kbps >= 8000:
		return 1080
	case kbps >= 3000:
		return 720
	case kbps >= 1500:
		return 480
	}
	return 360
}

// surround reports whether a player that copies a must decode more than two
// channels. Dolby Digital (Plus) is left to the codec lists: a device that
// takes it takes it in surround.
func surround(a *store.Stream) bool {
	return a != nil && a.Channels > 2 && a.Codec != "ac3" && a.Codec != "eac3"
}

// tooManyChannels reports whether a has too many channels to copy.
func (c Caps) tooManyChannels(a *store.Stream) bool {
	return surround(a) && c.MaxChannels > 0 && a.Channels > c.MaxChannels
}

// Decide builds a playback plan.
func Decide(cfg store.Config, f *store.File, req PlanRequest, remote bool) (*Plan, error) {
	info := f.Info
	if info == nil {
		return nil, fmt.Errorf("file has not been analysed yet; try again in a moment")
	}
	v := info.Video()
	if v == nil {
		return nil, fmt.Errorf("file has no video stream")
	}
	a := PickAudio(info, req.Audio, req.AudioLang)
	plan := &Plan{Duration: info.Duration, StartTime: info.StartTime, SessionID: req.SessionID, Remote: remote, Subtitle: req.Subtitle, Audio: -1}
	if a != nil {
		plan.Audio = a.Index
	}

	limit := req.MaxBitrate
	if remote && cfg.RemoteMaxBitrate > 0 && (limit == 0 || limit > cfg.RemoteMaxBitrate) {
		limit = cfg.RemoteMaxBitrate
	}
	plan.LimitKbps = limit
	srcKbps := int(info.Bitrate / 1000)

	var burn *store.Stream
	if req.Subtitle >= 0 {
		if s := info.StreamByIndex(req.Subtitle); s != nil && s.Type == "subtitle" && !s.TextSub {
			burn = s
		}
	}
	var reasons []string
	// The player draws PGS over the video when it can. Native HLS players
	// (Safari's, AirPlay) show the video where no overlay can follow, so
	// they still get them burned in.
	if burn != nil && IsPGS(burn.Codec) && !burn.External && req.Caps.PGS && req.Caps.MSE && !req.ForceHLS {
		burn = nil
		plan.DrawSubs = "pgs"
		reasons = append(reasons, "image subtitles drawn in the browser")
	}

	mode := req.Mode
	if mode == "" {
		mode = "auto"
	}
	vkey := VideoKey(v)
	ckey := ContainerKey(f.Path)

	// ---- direct play ----
	directOK := cfg.EnableDirectPlay
	if mode == "remux" || mode == "transcode" {
		directOK = false
		reasons = append(reasons, "forced "+mode)
	}
	if directOK {
		switch {
		case !req.Caps.Direct[ckey]:
			directOK = false
			reasons = append(reasons, "container "+ckey+" not supported")
		case !req.Caps.NativeVideo[vkey]:
			directOK = false
		case a != nil && !req.Caps.NativeAudio[a.Codec]:
			directOK = false
		case a != nil && DefaultAudio(info) != nil && a.Index != DefaultAudio(info).Index:
			directOK = false
			reasons = append(reasons, "non-default audio track")
		case req.Caps.tooManyChannels(a):
			directOK = false
		case overLimit(srcKbps, limit):
			directOK = false
		case burn != nil:
			directOK = false
		}
	}
	if directOK || (mode == "direct" && cfg.EnableDirectPlay) {
		plan.Method = "direct"
		plan.URL = fmt.Sprintf("/api/files/%d/direct?sid=%s", f.ID, url.QueryEscape(req.SessionID))
		plan.VideoCopy, plan.AudioCopy = true, true
		plan.Surround = surround(a)
		plan.VideoOut = describeVideo(v, true, 0, 0)
		if a != nil {
			plan.AudioOut = describeAudio(a, true, 0)
		}
		plan.Width, plan.Height, plan.Bitrate = v.Width, v.Height, srcKbps
		if mode == "direct" && !directOK {
			reasons = append(reasons, "forced direct play")
		}
		plan.Reasons = dedupe(reasons)
		return plan, nil
	}

	// Browsers without Media Source Extensions (older iOS) get HLS; so does
	// anyone who asks for it (AirPlay). Codec support then comes from what
	// the native player can decode.
	hls := !req.Caps.MSE || req.ForceHLS
	videoCaps, audioCaps := req.Caps.Video, req.Caps.Audio
	if hls {
		videoCaps, audioCaps = req.Caps.NativeVideo, req.Caps.NativeAudio
		plan.HLS = true
	}
	if !cfg.EnableRemux && !cfg.EnableTranscode {
		return nil, fmt.Errorf("direct play isn't possible (%s) and remuxing/transcoding are disabled", strings.Join(reasons, ", "))
	}

	// ---- audio: copy or transcode ----
	audioCopy, clientAudio := false, false
	channels := cfg.AudioChannels
	if req.Caps.MaxChannels > 0 {
		channels = min(channels, req.Caps.MaxChannels)
	}
	if a != nil {
		audioCopy = audioCaps[a.Codec] && a.CodecString != ""
		// MPEG-TS segments (HLS transcodes) can't carry FLAC/ALAC/Vorbis/Opus.
		if hls && audioCopy && (a.Codec == "flac" || a.Codec == "alac" || a.Codec == "vorbis" || a.Codec == "opus") {
			audioCopy = false
		}
		if !audioCopy && !hls && cfg.ClientAudio && slices.Contains(req.Caps.ClientAudio, a.Codec) {
			audioCopy, clientAudio = true, true
			reasons = append(reasons, fmt.Sprintf("audio codec %s converted in the browser", a.Codec))
		}
		if !audioCopy {
			reasons = append(reasons, fmt.Sprintf("audio codec %s not supported", a.Codec))
		} else if req.Caps.tooManyChannels(a) {
			audioCopy = false
			reasons = append(reasons, fmt.Sprintf("%s audio not supported", chStr(a.Channels)))
		}
		if a.Channels > 0 && a.Channels < channels {
			channels = a.Channels
		}
	}

	// What a remux sends: the video as it is plus the audio it outputs.
	audioKbps := 0
	if a != nil {
		audioKbps = int(a.Bitrate / 1000)
		if !audioCopy {
			audioKbps = AudioBitrate(cfg, channels)
		}
	}
	copyKbps := CopyKbps(info, v, audioKbps)

	// ---- video: copy or transcode ----
	videoCopy := cfg.EnableRemux && mode != "transcode"
	if !videoCaps[vkey] {
		if videoCopy {
			reasons = append(reasons, fmt.Sprintf("video codec %s not supported", vkey))
		}
		videoCopy = false
	}
	if overLimit(copyKbps, limit) {
		if videoCopy {
			reasons = append(reasons, fmt.Sprintf("bitrate %d kbps over %d kbps limit", copyKbps, limit))
		}
		videoCopy = false
	}
	if burn != nil {
		if videoCopy {
			reasons = append(reasons, "burning in "+burn.Codec+" subtitles")
		}
		videoCopy = false
	}
	if hls && videoCopy && !req.HLSCopy {
		reasons = append(reasons, "HLS can only remux files with a keyframe index (MKV)")
		videoCopy = false
	}
	if !videoCopy && !cfg.EnableTranscode {
		return nil, fmt.Errorf("video must be transcoded (%s) but transcoding is disabled", strings.Join(reasons, ", "))
	}

	// The hardware-encoder path goes through MPEG-TS, which can't carry
	// FLAC/ALAC/Vorbis: convert those to AAC.
	if !videoCopy && cfg.VideoEncoder == "h264_v4l2m2m" && audioCopy && a != nil && (a.Codec == "flac" || a.Codec == "alac" || a.Codec == "vorbis") {
		audioCopy = false
	}
	if req.SWEncode {
		cfg.VideoEncoder = "libx264"
	}
	p := Params{FileID: f.ID, SessionID: req.SessionID, VideoCopy: videoCopy, AudioCopy: audioCopy, Audio: plan.Audio, Burn: -1, Channels: channels, SW: req.SWEncode}
	if burn != nil {
		p.Burn = burn.Index
		plan.BurnSubs = true
	}
	vcodec := v.CodecString
	if videoCopy {
		plan.Width, plan.Height, plan.Bitrate = v.Width, v.Height, srcKbps
		plan.VideoOut = describeVideo(v, true, 0, 0)
	} else {
		br := limit
		if br <= 0 {
			// "Original" quality but must transcode: pick a sane target.
			br = min(max(srcKbps, 4000), 20000)
		}
		h := min(heightForBitrate(br), cfg.MaxTranscodeHeight)
		if v.Height > 0 && v.Height < h {
			h = v.Height
		}
		h -= h % 2
		if limit <= 0 {
			// A source's bitrate is for its own resolution: scaled down,
			// it's capped by the output's (a 4K remux at 15 Mbps would
			// otherwise become 720p at 15 Mbps).
			br = min(br, maxKbpsForHeight(h))
		}
		p.Bitrate, p.Height = br, h
		w := 0
		if v.Height > 0 {
			w = int(float64(v.Width)*float64(h)/float64(v.Height)) &^ 1
		}
		plan.Width, plan.Height, plan.Bitrate = w, h, br
		vcodec = h264CodecString(h)
		if cfg.VideoEncoder == "h264_v4l2m2m" {
			vcodec = "avc1.640028" // the Pi encoder always signals High@4.0
		}
		plan.VideoOut = fmt.Sprintf("H.264 %dp %s", h, kbpsStr(br))
		if cfg.VideoEncoder == "h264_v4l2m2m" {
			plan.VideoOut += " (hardware)"
		}
	}
	acodec := ""
	if a != nil {
		switch {
		case clientAudio:
			acodec = "mp4a.40.2"
			plan.ClientAudio = &ClientAudio{Codec: a.Codec, Channels: channels, Bitrate: AudioBitrate(cfg, channels)}
			plan.AudioOut = fmt.Sprintf("AAC %s %d kbps (browser)", chStr(channels), AudioBitrate(cfg, channels))
		case audioCopy:
			acodec = a.CodecString
			plan.Surround = surround(a)
			plan.AudioOut = describeAudio(a, true, 0)
		default:
			acodec = "mp4a.40.2"
			plan.Surround = channels > 2
			plan.AudioOut = fmt.Sprintf("AAC %s %d kbps", chStr(channels), AudioBitrate(cfg, channels))
			if req.VoiceBoost && channels == 2 && VoiceDownmix(a) != "" {
				p.Voice = true
				plan.AudioOut += ", voices boosted"
			}
		}
	}
	plan.VideoCopy, plan.AudioCopy = videoCopy, audioCopy
	if videoCopy {
		plan.Method = "remux"
	} else {
		plan.Method = "transcode"
	}
	codecs := vcodec
	if acodec != "" {
		codecs += "," + acodec
	}
	plan.Mime = fmt.Sprintf(`video/mp4; codecs="%s"`, codecs)
	plan.URL = fmt.Sprintf("/api/files/%d/stream?%s", f.ID, p.Query().Encode())
	if hls {
		plan.URL = fmt.Sprintf("/api/files/%d/hls/index.m3u8?%s", f.ID, p.Query().Encode())
		plan.Mime = "application/vnd.apple.mpegurl"
	}
	// Everything is copied and the player can remux the file itself: it
	// reads the original with range requests and no ffmpeg runs here. It
	// seeks through the file's keyframe index, which HLSCopy says exists.
	if !hls && videoCopy && (a == nil || audioCopy) && cfg.ClientRemux && req.HLSCopy &&
		slices.Contains(req.Caps.ClientRemux, ckey) && clientRemuxVideo[v.Codec] && (a == nil || clientRemuxAudio[a.Codec]) {
		plan.ClientRemux, plan.FragmentMs = true, cfg.FragmentMs
		plan.URL = fmt.Sprintf("/api/files/%d/direct?sid=%s&via=remux", f.ID, url.QueryEscape(req.SessionID))
		reasons = append(reasons, "remuxed in the browser")
	}
	plan.Reasons = dedupe(reasons)
	return plan, nil
}

func h264CodecString(h int) string {
	switch {
	case h <= 480:
		return "avc1.64001E" // High L3.0
	case h <= 720:
		return "avc1.64001F" // High L3.1
	default:
		return "avc1.640028" // High L4.0
	}
}

func h264Level(h int) string {
	switch {
	case h <= 480:
		return "3.0"
	case h <= 720:
		return "3.1"
	default:
		return "4.0"
	}
}

func AudioBitrate(cfg store.Config, channels int) int {
	if channels > 2 {
		return cfg.AudioBitrate * 2
	}
	return cfg.AudioBitrate
}

func chStr(ch int) string {
	switch ch {
	case 1:
		return "mono"
	case 2:
		return "stereo"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	}
	return fmt.Sprintf("%dch", ch)
}

func kbpsStr(k int) string {
	if k >= 1000 {
		return fmt.Sprintf("%.1f Mbps", float64(k)/1000)
	}
	return fmt.Sprintf("%d kbps", k)
}

func describeVideo(v *store.Stream, copy bool, h, br int) string {
	s := strings.ToUpper(v.Codec)
	if v.Codec == "h264" {
		s = "H.264"
	} else if v.Codec == "hevc" {
		s = "HEVC"
	}
	if v.Height > 0 {
		s += " " + ResLabel(v.Width, v.Height)
	}
	if v.HDR != "" {
		s += " " + v.HDR
	}
	if copy {
		s += " (copy)"
	}
	return s
}

// ResLabel names a resolution by width so scope films (1920x800) read as 1080p.
func ResLabel(w, h int) string {
	switch {
	case w >= 3200 || h >= 2000:
		return "4K"
	case w >= 1800 || h >= 1000:
		return "1080p"
	case w >= 1200 || h >= 700:
		return "720p"
	case w >= 900 || h >= 540:
		return "576p"
	}
	return fmt.Sprintf("%dp", h)
}

// CopiedAudio names an audio track that is played as it is.
func CopiedAudio(a *store.Stream) string { return describeAudio(a, true, 0) }

func describeAudio(a *store.Stream, copy bool, br int) string {
	s := strings.ToUpper(a.Codec) + " " + chStr(a.Channels)
	if copy {
		s += " (copy)"
	}
	return s
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Duration returns the file's duration (0 if unknown).
func (p Params) Duration(f *store.File) float64 {
	if f.Info != nil {
		return f.Info.Duration
	}
	return f.Duration
}
