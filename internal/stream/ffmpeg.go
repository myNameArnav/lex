package stream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/proc"
	"lex/internal/store"
)

// FFInfo describes the ffmpeg build.
type FFInfo struct {
	Path          string   `json:"path"`
	Probe         string   `json:"probe"`
	Version       string   `json:"version"`
	Encoders      []string `json:"encoders"` // relevant h264 encoders found
	HasZscale     bool     `json:"hasZscale"`
	HasTonemap    bool     `json:"hasTonemap"`
	V4L2Device    bool     `json:"v4l2Device"`   // hardware H.264 encoder works
	HEVCHWDecode  bool     `json:"hevcHwDecode"` // Raspberry Pi 4/5 stateless HEVC decoder (rpivid)
	HasDRMHwaccel bool     `json:"hasDrmHwaccel"`
	// Why HEVC hardware decoding is unavailable although /dev/video19
	// exists (e.g. /dev/media* not passed to the container).
	HEVCHWDecodeIssue string `json:"hevcHwDecodeIssue,omitempty"`
}

func DetectFFmpeg(ffmpeg, ffprobe string) FFInfo {
	fi := FFInfo{Path: ffmpeg, Probe: ffprobe}
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-version").Output(); err == nil {
		line, _, _ := strings.Cut(string(out), "\n")
		fi.Version = strings.TrimSpace(strings.TrimPrefix(line, "ffmpeg version "))
		if i := strings.Index(fi.Version, " Copyright"); i > 0 {
			fi.Version = fi.Version[:i]
		}
	}
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-encoders").Output(); err == nil {
		for _, enc := range []string{"libx264", "h264_v4l2m2m", "h264_omx", "h264_vaapi", "h264_videotoolbox"} {
			if bytes.Contains(out, []byte(" "+enc+" ")) {
				fi.Encoders = append(fi.Encoders, enc)
			}
		}
	}
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-filters").Output(); err == nil {
		fi.HasZscale = bytes.Contains(out, []byte(" zscale "))
		fi.HasTonemap = bytes.Contains(out, []byte(" tonemap "))
	}
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-hwaccels").Output(); err == nil {
		fi.HasDRMHwaccel = bytes.Contains(out, []byte("\ndrm"))
	}
	if _, err := os.Stat("/dev/video19"); err == nil && fi.HasDRMHwaccel {
		fi.HEVCHWDecodeIssue = hevcDecodeIssue("/dev")
		fi.HEVCHWDecode = fi.HEVCHWDecodeIssue == ""
	}
	// Only trust the hardware encoder after a real (tiny) test encode.
	if _, err := os.Stat("/dev/video11"); err == nil && slices.Contains(fi.Encoders, "h264_v4l2m2m") {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25",
			"-frames:v", "10", "-pix_fmt", "yuv420p", "-c:v", "h264_v4l2m2m", "-b:v", "1M", "-f", "null", "-").Run()
		cancel()
		fi.V4L2Device = err == nil
	}
	return fi
}

// Progress is parsed from ffmpeg's -progress output.
type Progress struct {
	Frame      int64   `json:"frame"`
	FPS        float64 `json:"fps"`
	Speed      float64 `json:"speed"`
	OutTime    float64 `json:"outTime"`
	Bitrate    string  `json:"bitrate"`
	TotalSize  int64   `json:"totalSize"`
	Updated    int64   `json:"updated"` // unix ms
	CPUPercent float64 `json:"cpu"`
	Throttled  bool    `json:"throttled"`
	// Suspended: paused by the server because it's far ahead of the
	// player (see pace.go).
	Suspended bool   `json:"suspended,omitempty"`
	Exited    bool   `json:"exited"`
	Error     string `json:"error,omitempty"`
}

type Job struct {
	release func() // frees its transcode or remux slot
	Params  Params
	Args    []string
	Started time.Time
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	Stdout  io.ReadCloser

	mu       sync.Mutex
	prog     Progress
	stderr   []string
	done     chan struct{}
	lastCPU  float64
	lastCPUt time.Time
	// suspended: ffmpeg is stopped (SIGSTOP) by pacing; stopped is set
	// once Stop ran, after which it is never suspended again.
	suspended bool
	stopped   bool
}

func (j *Job) Progress() Progress {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := j.prog
	p.Suspended = j.suspended
	// When the client's buffer is full, ffmpeg blocks on the pipe and stops
	// reporting progress: that's throttling, not a stall.
	if !p.Exited && p.Updated > 0 && time.Since(time.UnixMilli(p.Updated)) > 2*time.Second {
		p.Throttled = true
		p.Speed = 0
		p.FPS = 0
	}
	return p
}

func (j *Job) Pid() int {
	if j.cmd != nil && j.cmd.Process != nil {
		return j.cmd.Process.Pid
	}
	return 0
}

func (j *Job) Done() <-chan struct{} { return j.done }

// Stop ends the job, continuing it first if pacing suspended it so it can
// exit (and never leaves a stopped ffmpeg behind).
func (j *Job) Stop() {
	j.mu.Lock()
	j.stopped = true
	j.resumeLocked()
	j.mu.Unlock()
	j.cancel()
}

// Suspend pauses ffmpeg (stage one; a second stage then just waits for
// input). It reports whether the job is now suspended.
func (j *Job) Suspend() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.suspended || j.stopped || j.prog.Exited || j.cmd == nil {
		return j.suspended
	}
	j.suspended = proc.Suspend(j.cmd.Process)
	return j.suspended
}

// Resume continues a job paused by Suspend.
func (j *Job) Resume() {
	j.mu.Lock()
	j.resumeLocked()
	j.mu.Unlock()
}

func (j *Job) resumeLocked() {
	if j.suspended {
		if j.cmd != nil {
			proc.Resume(j.cmd.Process)
		}
		j.suspended = false
	}
}

// Suspended reports whether pacing has the job paused.
func (j *Job) Suspended() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.suspended
}

func (j *Job) StderrTail() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return strings.Join(j.stderr, "\n")
}

// SampleCPU updates the job's CPU% from /proc (Linux only).
func (j *Job) SampleCPU() {
	pid := j.Pid()
	if pid == 0 {
		return
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return
	}
	s := string(b)
	if i := strings.LastIndexByte(s, ')'); i > 0 {
		s = s[i+2:]
	}
	f := strings.Fields(s)
	if len(f) < 13 {
		return
	}
	ut, _ := strconv.ParseFloat(f[11], 64)
	st, _ := strconv.ParseFloat(f[12], 64)
	secs := (ut + st) / 100 // USER_HZ
	now := time.Now()
	j.mu.Lock()
	if !j.lastCPUt.IsZero() {
		dt := now.Sub(j.lastCPUt).Seconds()
		if dt > 0 {
			j.prog.CPUPercent = (secs - j.lastCPU) / dt * 100
		}
	}
	j.lastCPU, j.lastCPUt = secs, now
	j.mu.Unlock()
}

// Command is one or two chained ffmpeg invocations. The Raspberry Pi's
// h264_v4l2m2m encoder emits Annex-B without the extradata the MP4 muxer
// needs, so its output goes through MPEG-TS and a second, copy-only ffmpeg
// builds the fragmented MP4 (the TS demuxer recovers SPS/PPS).
type Command struct {
	Args   []string
	Stage2 []string
}

// HWEncode reports whether a transcode uses the V4L2 hardware encoder.
func HWEncode(cfg store.Config, p Params) bool {
	return !p.VideoCopy && !p.SW && cfg.VideoEncoder == "h264_v4l2m2m"
}

// BuildArgs creates the ffmpeg command line(s) for a job.
func BuildArgs(cfg store.Config, ff FFInfo, f *store.File, p Params) (Command, error) {
	if p.SW {
		cfg.VideoEncoder = "libx264"
	}
	silence := ""
	stage1 := p
	if HWEncode(cfg, p) {
		// Silence joins in the second stage: MPEG-TS can't carry every
		// codec, nor half a second of TrueHD so that it's recognised.
		if silence = silenceEncoder(f.Info, p); silence != "" {
			stage1.Audio = -1
		}
	}
	args, err := buildArgs(cfg, ff, f, stage1)
	if err != nil || !HWEncode(cfg, p) {
		return Command{Args: args}, err
	}
	// Swap the MP4 output for MPEG-TS and add the remux stage.
	mp4 := len(args)
	for i, a := range args {
		if a == "-f" && i+1 < len(args) && args[i+1] == "mp4" {
			mp4 = i
			break
		}
	}
	out := append([]string{}, args[:mp4]...)
	out = append(out, "-f", "mpegts", "-mpegts_copyts", "1", "pipe:1")
	stage2 := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-copyts", "-f", "mpegts", "-i", "pipe:0"}
	if silence != "" {
		stage2 = append(stage2, silenceInput(f.Info, p)...)
		stage2 = append(stage2, "-map", "0", "-c:v", "copy")
		stage2 = append(stage2, silenceOutput(1, silence, p)...)
	} else {
		stage2 = append(stage2, "-map", "0", "-c", "copy")
		if a := f.Info.StreamByIndex(p.Audio); a != nil && (!p.AudioCopy || a.Codec == "aac") {
			stage2 = append(stage2, "-bsf:a", "aac_adtstoasc")
		}
		if a := f.Info.StreamByIndex(p.Audio); a != nil && p.AudioCopy && a.Codec == "truehd" {
			stage2 = append(stage2, "-strict", "experimental")
		}
	}
	// delay_moov: the AAC AudioSpecificConfig only exists once
	// aac_adtstoasc has seen a packet; writing the moov earlier leaves an
	// esds without it, which Chrome's MSE parser rejects.
	stage2 = append(stage2, "-avoid_negative_ts", "disabled",
		"-f", "mp4", "-movflags", "+frag_keyframe+empty_moov+delay_moov+default_base_moof+frag_discont",
		"-min_frag_duration", strconv.Itoa(cfg.FragmentMs*1000), "pipe:1")
	return Command{Args: out, Stage2: stage2}, nil
}

// silenceEncoders are ffmpeg's own encoders for the codecs a stream can
// copy, for Params.Silence: the player expects the codec it was promised.
var silenceEncoders = map[string]string{
	"aac": "aac", "ac3": "ac3", "eac3": "eac3", "truehd": "truehd", "dts": "dca", "flac": "flac", "alac": "alac", "opus": "opus",
}

// silenceEncoder returns the encoder for p.Silence, or "" for none.
func silenceEncoder(info *store.MediaInfo, p Params) string {
	if !p.Silence || info == nil {
		return ""
	}
	a := info.StreamByIndex(p.Audio)
	switch {
	case a == nil || a.Type != "audio":
		return ""
	case p.AudioCopy:
		return silenceEncoders[a.Codec]
	}
	return "aac"
}

// silenceInput is the ffmpeg input for p.Silence. A stream needs a packet
// of every track: the (E-)AC-3 and TrueHD sample entries are built from
// one, and browsers play no picture beside an empty audio track.
//
// Copied video arrives in moments, and the player stretches the audio once
// it has it all (mse.js, finishTail): under a second tells it to. A
// transcode arrives as it's made, so its silence lasts as long as it does.
func silenceInput(info *store.MediaInfo, p Params) []string {
	in := []string{"-f", "lavfi", "-itsoffset", strconv.FormatFloat(p.Start+info.StartTime, 'f', 3, 64)}
	if p.VideoCopy {
		in = append(in, "-t", "0.5")
	}
	return append(in, "-i", "anullsrc=r=48000:cl=stereo")
}

func silenceOutput(input int, encoder string, p Params) []string {
	out := []string{"-map", fmt.Sprintf("%d:0", input), "-c:a", encoder, "-strict", "experimental"}
	if !p.VideoCopy {
		out = append(out, "-shortest")
	}
	return out
}

// NoAudioFound reports whether the second stage of a hardware encode gave
// up because the first one sent no audio it could identify, from what
// ffmpeg printed. An encoder that fails sends no video either, and the
// second stage then complains about its input instead.
func NoAudioFound(stderr string) bool {
	return strings.Contains(stderr, "sample rate not set") || strings.Contains(stderr, "Cannot map stream #0:1 - unsupported type")
}

func buildArgs(cfg store.Config, ff FFInfo, f *store.File, p Params) ([]string, error) {
	info := f.Info
	if info == nil {
		return nil, fmt.Errorf("file not probed")
	}
	v := info.Video()
	if v == nil {
		return nil, fmt.Errorf("no video stream")
	}
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:3", "-stats_period", "1"}
	if !p.VideoCopy {
		threads := cfg.TranscodeThreads
		if threads > 0 {
			args = append(args, "-threads", strconv.Itoa(threads))
		}
	}
	if !p.VideoCopy && p.HW && v.Codec == "hevc" {
		// Hardware HEVC decode; frames come back to system memory, so the
		// rest of the software filter chain is unchanged.
		args = append(args, "-hwaccel", "drm")
	}
	if p.Start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(p.Start, 'f', 3, 64))
	}
	input := f.Path
	if p.Input != "" {
		input = p.Input
	}
	// Keep source timestamps so the player's timeline equals the file's.
	args = append(append(args, "-copyts", "-fflags", "+genpts"), proc.LocalInput(input)...)
	if !p.VideoCopy && p.Burn >= 0 {
		// Subtitles to burn in come from a second demuxer on the same file:
		// sharing one demuxer with the audio stream roughly halves overlay
		// throughput (ffmpeg's sub2video scheduling stalls on interleaving).
		if p.Start > 0 {
			args = append(args, "-ss", strconv.FormatFloat(p.Start, 'f', 3, 64))
		}
		args = append(append(args, "-copyts"), proc.LocalInput(input)...)
	}

	var audio *store.Stream
	if p.Audio >= 0 {
		audio = info.StreamByIndex(p.Audio)
		if audio == nil || audio.Type != "audio" {
			audio = nil
		}
	}
	silence := silenceEncoder(info, p)
	if silence != "" {
		args = append(args, silenceInput(info, p)...)
	}

	if p.VideoCopy {
		args = append(args, "-map", fmt.Sprintf("0:%d", v.Index), "-c:v", "copy")
		if v.Codec == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
	} else {
		var filters []string
		h := p.Height
		if h <= 0 {
			h = 720
		}
		needScale := v.Height > h
		hdr := v.HDR != ""
		if needScale {
			filters = append(filters, fmt.Sprintf("scale=-2:%d:flags=fast_bilinear", h))
		}
		if hdr && cfg.Tonemap && ff.HasZscale && ff.HasTonemap {
			filters = append(filters, "zscale=t=linear:npl=100", "format=gbrpf32le", "zscale=p=bt709", "tonemap=tonemap=hable:desat=0", "zscale=t=bt709:m=bt709:r=tv")
		}
		filters = append(filters, "format=yuv420p")
		chain := strings.Join(filters, ",")
		if p.Burn >= 0 {
			// Scale first, then overlay subtitles scaled to match: overlaying
			// full-size 10-bit frames is much slower on small CPUs.
			args = append(args, "-filter_complex", fmt.Sprintf("[0:%d]%s[v0];[1:%d][v0]scale2ref[s][v1];[v1][s]overlay=eof_action=pass:repeatlast=0:format=yuv420[v]", v.Index, chain, p.Burn), "-map", "[v]")
		} else {
			args = append(args, "-map", fmt.Sprintf("0:%d", v.Index), "-vf", chain)
		}
		fps := v.FrameRate
		if fps <= 0 || fps > 120 {
			fps = 24
		}
		gop := int(fps*float64(cfg.KeyframeSec) + 0.5)
		br := p.Bitrate
		if br <= 0 {
			br = 4000
		}
		switch cfg.VideoEncoder {
		case "h264_v4l2m2m":
			args = append(args, "-c:v", "h264_v4l2m2m", "-b:v", fmt.Sprintf("%dk", br), "-g", strconv.Itoa(gop), "-bf", "0", "-num_capture_buffers", "32")
		default:
			args = append(args, "-c:v", "libx264", "-preset", cfg.X264Preset, "-crf", strconv.Itoa(cfg.X264CRF),
				"-maxrate", fmt.Sprintf("%dk", br), "-bufsize", fmt.Sprintf("%dk", br*2),
				"-profile:v", "high", "-level:v", h264Level(h), "-g", strconv.Itoa(gop), "-keyint_min", strconv.Itoa(gop),
				"-sc_threshold", "0", "-x264-params", "rc-lookahead=10:ref=2")
		}
	}
	if silence != "" {
		input := 1
		if !p.VideoCopy && p.Burn >= 0 {
			input = 2
		}
		args = append(args, silenceOutput(input, silence, p)...)
	} else if audio != nil {
		args = append(args, "-map", fmt.Sprintf("0:%d", audio.Index))
		if p.AudioCopy {
			args = append(args, "-c:a", "copy")
		} else {
			ch := p.Channels
			if ch <= 0 {
				ch = 2
			}
			if f := VoiceDownmix(audio); p.Voice && ch == 2 && f != "" {
				args = append(args, "-af", f)
			}
			// The fast coder takes about half the CPU of the default
			// (twoloop) on a Pi 4 at no audible cost at these bitrates, and
			// shortens the wait for the first fragment after a seek.
			args = append(args, "-c:a", "aac", "-aac_coder", "fast", "-ac", strconv.Itoa(ch), "-b:a", fmt.Sprintf("%dk", AudioBitrate(cfg, ch)))
			if audio.SampleRate > 48000 {
				args = append(args, "-ar", "48000")
			}
		}
	}
	movflags := "+frag_keyframe+empty_moov+default_base_moof+frag_discont"
	if audio != nil && p.AudioCopy && (audio.Codec == "ac3" || audio.Codec == "eac3" || audio.Codec == "truehd") {
		// The (E-)AC-3 and TrueHD sample entries are built from the first
		// packet, so the moov has to wait for it.
		movflags = "+frag_keyframe+empty_moov+delay_moov+default_base_moof+frag_discont"
	}
	if audio != nil && p.AudioCopy && audio.Codec == "truehd" {
		// ffmpeg calls TrueHD in MP4 experimental. DTS needs neither.
		args = append(args, "-strict", "experimental")
	}
	// A duration cutoff can split a GOP between dependent frames. Firefox's
	// MSE parser can then discard frames until the next keyframe, leaving a
	// permanent playback hole despite a healthy download. Use the duration
	// as a minimum and let frag_keyframe choose every fragment boundary.
	args = append(args,
		"-map_metadata", "-1", "-map_chapters", "-1", "-sn", "-dn",
		"-avoid_negative_ts", "disabled", "-max_muxing_queue_size", "4096",
		"-f", "mp4", "-movflags", movflags,
		"-min_frag_duration", strconv.Itoa(cfg.FragmentMs*1000),
		"pipe:1")
	return args, nil
}

// ReadHead reads the start of a job's MP4 into buf, up to at least the size
// of its moov box. incomplete reports a moov without one: ffmpeg found no
// packet to build an (E-)AC-3 or TrueHD sample entry from (the track ended
// before Params.Start), wrote what it had and exited as if all was well.
func ReadHead(r io.Reader, buf []byte) (n int, incomplete bool, err error) {
	if n, err = io.ReadAtLeast(r, buf, 8); err != nil {
		return n, false, err
	}
	moov := int(min(binary.BigEndian.Uint32(buf), uint32(len(buf)))) // after the ftyp
	if moov+8 > len(buf) {
		return n, false, nil
	}
	if n < moov+8 {
		var m int
		m, err = io.ReadAtLeast(r, buf[n:], moov+8-n)
		if n += m; err != nil {
			return n, false, err
		}
	}
	return n, string(buf[moov:moov+8]) == "\x00\x00\x00\x00moov", nil
}

// StartJob launches ffmpeg (and the optional remux stage). Stdout carries
// the fragmented MP4.
//
// All pipes are created with os.Pipe so that cmd.Wait (run in a goroutine)
// never closes a read end that a reader is still draining.
func StartJob(ffmpeg string, c Command, p Params, nice int) (*Job, error) {
	args := c.Args
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.WaitDelay = 3 * time.Second
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
	}
	pipe := func() (*os.File, *os.File, error) {
		r, w, err := os.Pipe()
		if err == nil {
			files = append(files, r, w)
		}
		return r, w, err
	}
	outR, outW, err := pipe()
	if err != nil {
		cancel()
		return nil, err
	}
	pr, pw, err := pipe()
	if err != nil {
		cancel()
		closeAll()
		return nil, err
	}
	errR, errW, err := pipe()
	if err != nil {
		cancel()
		closeAll()
		return nil, err
	}
	cmd.Stderr = errW
	cmd.ExtraFiles = []*os.File{pw}
	var stage2 *exec.Cmd
	var midR, midW *os.File
	if len(c.Stage2) > 0 {
		if midR, midW, err = pipe(); err != nil {
			cancel()
			closeAll()
			return nil, err
		}
		cmd.Stdout = midW
		stage2 = exec.CommandContext(ctx, ffmpeg, c.Stage2...)
		stage2.WaitDelay = 3 * time.Second
		stage2.Stdin, stage2.Stdout, stage2.Stderr = midR, outW, errW
	} else {
		cmd.Stdout = outW
	}
	j := &Job{Params: p, Args: append(append([]string{}, args...), c.Stage2...), Started: time.Now(), cmd: cmd, cancel: cancel, Stdout: outR, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		cancel()
		closeAll()
		return nil, err
	}
	if stage2 != nil {
		if err := stage2.Start(); err != nil {
			cancel()
			cmd.Wait()
			closeAll()
			return nil, err
		}
		midR.Close()
		midW.Close()
	}
	// The children own the write ends now.
	outW.Close()
	pw.Close()
	errW.Close()
	stderr, stderrRead := errR, make(chan struct{})
	proc.Nice(cmd.Process.Pid, nice)
	j.mu.Lock()
	j.prog.Updated = time.Now().UnixMilli()
	j.prog.OutTime = p.Start
	j.mu.Unlock()

	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), "=")
			if !ok {
				continue
			}
			j.mu.Lock()
			switch k {
			case "frame":
				j.prog.Frame, _ = strconv.ParseInt(v, 10, 64)
			case "fps":
				j.prog.FPS, _ = strconv.ParseFloat(v, 64)
			case "speed":
				j.prog.Speed, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "x"), 64)
			case "out_time_us":
				if us, err := strconv.ParseInt(v, 10, 64); err == nil && us > 0 {
					// Relative to the seek point, even with -copyts.
					j.prog.OutTime = p.Start + float64(us)/1e6
				}
			case "bitrate":
				j.prog.Bitrate = strings.TrimSpace(v)
			case "total_size":
				j.prog.TotalSize, _ = strconv.ParseInt(v, 10, 64)
			case "progress":
				j.prog.Updated = time.Now().UnixMilli()
			}
			j.mu.Unlock()
		}
		pr.Close()
	}()
	go func() {
		defer close(stderrRead)
		defer stderr.Close()
		sc := bufio.NewScanner(stderr)
		hw := usesHWAccel(args)
		for sc.Scan() {
			line := sc.Text()
			if hw && hwDecodeFailure(line) {
				NoteHWFallback("transcode", line)
				hw = false // once per job
			}
			j.mu.Lock()
			j.stderr = append(j.stderr, line)
			if len(j.stderr) > 30 {
				j.stderr = j.stderr[len(j.stderr)-30:]
			}
			j.mu.Unlock()
		}
	}()
	go func() {
		err := cmd.Wait()
		if stage2 != nil {
			// Stage 1 closing its stdout lets stage 2 finish the MP4.
			if err2 := stage2.Wait(); err == nil {
				err = err2
			}
		}
		// Whoever waits for Done reads StderrTail next.
		select {
		case <-stderrRead:
		case <-time.After(time.Second):
		}
		j.mu.Lock()
		j.prog.Exited = true
		if err != nil && ctx.Err() == nil {
			j.prog.Error = err.Error()
		}
		j.mu.Unlock()
		cancel()
		close(j.done)
	}()
	return j, nil
}
