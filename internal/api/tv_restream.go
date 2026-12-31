package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"lex/internal/proc"
	"lex/internal/store"
)

// A live channel is fetched once however many are watching it. A restream
// runs one ffmpeg (the ingest) that reads the channel (HTTPS, HLS demuxing
// and, for video that isn't H.264, the encode: the costly parts) and writes
// MPEG-TS. Every viewer gets a copy of that through a small ffmpeg of its
// own that only remuxes it to fragmented MP4 for the browser: so each
// player's MP4 starts at 0 and at a keyframe, with the leading frames of an
// open GOP dropped (see viewerArgs), as when each viewer had their own fetch.
//
// A viewer joining a running channel starts where a viewer who tuned in
// with the channel would be playing now: the first keyframe's timestamp
// plus the time since it came (the playhead). The ingest reads a live HLS
// channel in bursts, from a few segments back, and that lead is the
// player's buffer, so a joiner gets the same buffer as the first viewer,
// and people watching together see the same picture. The restream keeps
// the stream from the keyframe at the playhead, a segment per GOP, and
// sends a joiner that with the latest PAT and PMT ahead of it. When the
// last viewer leaves, the ingest runs on for restreamGrace, so flipping
// back to a channel is instant.

var (
	restreamGrace = 15 * time.Second
	// joinBack is how far back joiners start when keyframes carry no
	// timestamps to place the playhead by.
	joinBack = 3 * time.Second
	// gopLimit caps the stream kept for joiners; past it (a huge bitrate or
	// keyframes far apart) joiners wait for the next keyframe instead.
	gopLimit = 32 << 20
	// viewerQueueLimit is how much a viewer may fall behind before it's
	// dropped (its player shows the error and a Retry).
	viewerQueueLimit = 32 << 20
)

// restreams are the channels being fetched, by restreamKey.
type restreams struct {
	mu sync.Mutex
	m  map[string]*restream
}

type restream struct {
	key     string
	name    string // the channel's, for the log
	probe   streamProbe
	convert bool
	stderr  lockedBuffer
	cancel  context.CancelFunc
	// ready is closed at the ingest's first output, or when it ends
	// without any (err then says why).
	ready chan struct{}
	err   error

	mu       sync.Mutex
	viewers  map[*restreamViewer]bool
	done     bool
	idle     *time.Timer
	pat, pmt []byte // the latest of each, one TS packet
	pmtPID   int
	videoPID int         // 0 until the PMT names one (or for radio)
	segs     []tsSegment // the stream from the playhead's keyframe
	segBytes int
	// The playhead: anchorPTS (90 kHz) was playing at anchorAt.
	anchorAt  time.Time
	anchorPTS int64
	lastPTS   int64
}

// tsSegment is the stream from one video keyframe to the next.
type tsSegment struct {
	at   time.Time // when its keyframe came
	pts  int64     // its keyframe's, -1 for none
	data []byte
}

// restreamViewer is one player's copy of a restream.
type restreamViewer struct {
	ch     chan []byte
	queued int // bytes in ch; under the restream's mu
}

// restreamKey names a channel's restream: the same channel read the same
// way. A stream edited since (address, headers, conversion settings) gets
// a new one; the old one ends when its viewers leave.
func restreamKey(channel string, ingest []string) string {
	return channel + "\x00" + strings.Join(ingest, "\x00")
}

// ingestArgs are the ingest ffmpeg's arguments: the channel's first video
// and audio (H.264 and AAC, converting what isn't) as MPEG-TS on stdout.
func (s *Server) ingestArgs(st store.TVStream, p streamProbe, cfg store.Config) []string {
	args := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error"}, inputArgs(st)...)
	sel := "0:"
	if p.Program >= 0 {
		sel = fmt.Sprintf("0:p:%d:", p.Program)
	}
	if p.Video != "" {
		args = append(args, "-map", sel+"v:0")
	}
	if p.Audio != "" {
		args = append(args, "-map", sel+"a:0")
	}
	args = append(args, "-sn", "-dn")
	if p.Video == "" || p.Video == "h264" {
		args = append(args, "-c:v", "copy")
	} else {
		h := p.Height
		if cfg.MaxTranscodeHeight > 0 && (h <= 0 || h > cfg.MaxTranscodeHeight) {
			h = cfg.MaxTranscodeHeight
		}
		if h > 0 {
			args = append(args, "-vf", fmt.Sprintf("scale=-2:'min(%d,ih)',format=yuv420p", h))
		}
		if cfg.VideoEncoder == "h264_v4l2m2m" && s.FF.V4L2Device {
			args = append(args, "-c:v", "h264_v4l2m2m", "-b:v", "4000k", "-g", "50", "-bf", "0", "-num_capture_buffers", "32")
		} else {
			args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", "5000k", "-bufsize", "10000k", "-g", "50", "-sc_threshold", "0")
		}
	}
	if p.Audio == "aac" {
		args = append(args, "-c:a", "copy")
	} else if p.Audio != "" {
		args = append(args, "-c:a", "aac", "-aac_coder", "fast", "-ac", "2", "-b:a", "160k")
	}
	return append(args, "-f", "mpegts", "pipe:1")
}

// viewerArgs remux a restream's MPEG-TS (stdin) to the fragmented MP4 a
// browser plays.
func viewerArgs(p streamProbe) []string {
	// The PAT, PMT and a keyframe come first, so a short probe will do.
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-probesize", "1000000", "-analyzeduration", "1000000", "-fpsprobesize", "0",
		"-f", "mpegts", "-i", "pipe:0"}
	if p.Video != "" {
		// Joining a live stream starts at a keyframe, but with open GOPs
		// the B-frames after it may show before it and lean on the GOP
		// before, which was never sent. Chrome skips them; macOS's decoder
		// (Firefox, Safari) fails the whole stream. Drop them: only at the
		// start, so a provider whose timestamps jump back later loses nothing.
		args = append(args, "-map", "0:v:0", "-c:v", "copy", "-bsf:v", "noise=drop='lt(pts,startpts)*lt(n,30)'")
	}
	if p.Audio != "" {
		// MPEG-TS carries AAC with ADTS headers, which MP4 can't hold.
		args = append(args, "-map", "0:a:0", "-c:a", "copy", "-bsf:a", "aac_adtstoasc")
	}
	// delay_moov: the header waits for the first packets, so it carries
	// the AAC config that aac_adtstoasc only learns from them. Without it
	// the header has none: Chrome guesses, Firefox plays no sound.
	return append(args, "-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof+delay_moov", "-frag_duration", "2000000", "pipe:1")
}

var (
	errTooManyLive = errors.New("Too many live channels are playing")
	errNoSlot      = errors.New("The server is already converting as many videos as it’s allowed to")
)

// joinRestream returns a viewer of the channel's restream, starting the
// restream when there's none, and whether it started it.
func (s *Server) joinRestream(channel string, st store.TVStream, p streamProbe) (*restream, *restreamViewer, bool, error) {
	cfg := s.St.Config()
	ingest := s.ingestArgs(st, p, cfg)
	key := restreamKey(channel, ingest)
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if s.live.m == nil {
		s.live.m = map[string]*restream{}
	}
	if rs := s.live.m[key]; rs != nil {
		if v := rs.join(); v != nil {
			return rs, v, false, nil
		}
		// It ended just now.
		delete(s.live.m, key)
	}
	if len(s.live.m) >= maxLiveStreams {
		return nil, nil, false, errTooManyLive
	}
	rs := &restream{key: key, name: st.Name, probe: p, convert: p.Video != "" && p.Video != "h264",
		ready: make(chan struct{}), viewers: map[*restreamViewer]bool{}}
	slot := ""
	if rs.convert && s.Sess != nil && s.Sess.Slots != nil {
		slot = "live-" + store.RandomToken(6)
		if !s.Sess.Slots.Acquire(slot, cfg.MaxTranscodes) {
			return nil, nil, false, errNoSlot
		}
	}
	// The first viewer is in before anything is read, so it gets the
	// stream from its start.
	v := rs.join()
	ctx, cancel := context.WithCancel(context.Background())
	rs.cancel = cancel
	cmd := exec.CommandContext(ctx, s.FF.Path, ingest...)
	cmd.Stderr = &rs.stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		if slot != "" {
			s.Sess.Slots.Release(slot)
		}
		return nil, nil, false, err
	}
	if cfg.FFmpegNice > 0 {
		proc.Nice(cmd.Process.Pid, cfg.FFmpegNice)
	}
	s.live.m[key] = rs
	s.Log.Debugf("Live TV: fetching %s", st.Name)
	go func() {
		start := time.Now()
		got := rs.pump(out)
		if got {
			cancel()
		} else {
			// ffmpeg closes stdout before it has said why it failed. Let it
			// finish, but not for long.
			defer time.AfterFunc(2*time.Second, cancel).Stop()
		}
		_ = cmd.Wait()
		cancel()
		if !got {
			rs.err = errors.New(ffmpegMsg(streamError(rs.stderr.String(), st), errors.New("no output")))
			close(rs.ready)
		}
		if slot != "" {
			s.Sess.Slots.Release(slot)
		}
		s.live.mu.Lock()
		if s.live.m[key] == rs {
			delete(s.live.m, key)
		}
		s.live.mu.Unlock()
		msg := streamError(rs.stderr.String(), st)
		if rs.err != nil || (msg != "" && ctx.Err() == nil) {
			s.Log.Warnf("Live TV: %s ended: %s", st.Name, msg)
		}
		s.Log.Debugf("Live TV: stopped fetching %s after %s", st.Name, time.Since(start).Round(time.Second))
	}()
	return rs, v, true, nil
}

// join adds a viewer, nil when the restream has ended. Unless it's the
// first, it starts with the PAT, PMT and the stream since the latest
// keyframe.
func (rs *restream) join() *restreamViewer {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.done {
		return nil
	}
	if rs.idle != nil {
		rs.idle.Stop()
		rs.idle = nil
	}
	v := &restreamViewer{ch: make(chan []byte, 4096)}
	if rs.pat != nil && rs.pmt != nil && len(rs.segs) > 0 {
		// The keyframe at the playhead, else the oldest kept.
		from, now := 0, time.Now()
		for i, sg := range rs.segs {
			if rs.played(sg, now) {
				from = i
			}
		}
		head := make([]byte, 0, 2*tsPacket+rs.segBytes)
		head = append(append(head, rs.pat...), rs.pmt...)
		for _, sg := range rs.segs[from:] {
			head = append(head, sg.data...)
		}
		v.ch <- head
		v.queued = len(head)
	}
	rs.viewers[v] = true
	return v
}

// leave removes a viewer; the last one out starts the grace period.
func (rs *restream) leave(v *restreamViewer) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if !rs.viewers[v] {
		return
	}
	delete(rs.viewers, v)
	close(v.ch)
	if len(rs.viewers) == 0 && !rs.done && rs.idle == nil {
		var t *time.Timer
		t = time.AfterFunc(restreamGrace, func() {
			rs.mu.Lock()
			// Not if someone joined meanwhile (and maybe left again,
			// with a timer of their own).
			stop := len(rs.viewers) == 0 && rs.idle == t
			rs.mu.Unlock()
			if stop {
				rs.cancel()
			}
		})
		rs.idle = t
	}
}

// took marks n bytes of v's queue as sent on.
func (rs *restream) took(v *restreamViewer, n int) {
	rs.mu.Lock()
	v.queued -= n
	rs.mu.Unlock()
}

// count is how many are watching.
func (rs *restream) count() int {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return len(rs.viewers)
}

// pump reads the ingest's MPEG-TS, keeping what joiners need and passing
// each piece to every viewer, until it ends. It returns whether anything came.
func (rs *restream) pump(out io.Reader) bool {
	buf := make([]byte, 348*tsPacket) // about 64 KB
	var rest int                      // bytes of a partial packet at the start of buf
	got := false
	for {
		n, err := out.Read(buf[rest:])
		n += rest
		whole := n - n%tsPacket
		if whole > 0 {
			chunk := make([]byte, whole)
			copy(chunk, buf[:whole])
			rs.feed(chunk)
			if !got {
				got = true
				close(rs.ready)
			}
		}
		rest = copy(buf, buf[whole:n])
		if err != nil {
			break
		}
	}
	rs.mu.Lock()
	rs.done = true
	if rs.idle != nil {
		rs.idle.Stop()
	}
	for v := range rs.viewers {
		close(v.ch)
		delete(rs.viewers, v)
	}
	rs.mu.Unlock()
	return got
}

// feed takes whole TS packets from the ingest.
func (rs *restream) feed(chunk []byte) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	// Where keyframes start in chunk.
	var keys []int
	for i := 0; i+tsPacket <= len(chunk); i += tsPacket {
		pkt := chunk[i : i+tsPacket]
		if pkt[0] != 0x47 {
			continue
		}
		switch pid := tsPID(pkt); {
		case pid == 0:
			if pmt := patPMT(pkt); pmt > 0 {
				rs.pat = append(rs.pat[:0], pkt...)
				rs.pmtPID = pmt
			}
		case pid == rs.pmtPID && rs.pmtPID != 0:
			if video, ok := pmtVideo(pkt); ok {
				rs.pmt = append(rs.pmt[:0], pkt...)
				rs.videoPID = video
			}
		case pid == rs.videoPID && rs.videoPID != 0 && tsKeyframe(pkt):
			keys = append(keys, i)
		}
	}
	rs.keep(chunk, keys, time.Now())
	for v := range rs.viewers {
		if v.queued+len(chunk) > viewerQueueLimit || len(v.ch) == cap(v.ch) {
			// Too far behind: let it go rather than hold everyone up.
			delete(rs.viewers, v)
			close(v.ch)
			continue
		}
		v.queued += len(chunk)
		v.ch <- chunk
	}
}

// keep adds chunk to the stream kept for joiners, starting a segment at
// each keyframe, and drops what no joiner will need.
func (rs *restream) keep(chunk []byte, keys []int, now time.Time) {
	start := 0
	for _, k := range append(keys, len(chunk)) {
		if k > start && len(rs.segs) > 0 {
			last := &rs.segs[len(rs.segs)-1]
			last.data = append(last.data, chunk[start:k]...)
			rs.segBytes += k - start
		}
		if k < len(chunk) {
			pts := tsPTS(chunk[k : k+tsPacket])
			if pts >= 0 && (rs.anchorAt.IsZero() || pts < rs.lastPTS || pts > rs.lastPTS+60*90000) {
				// The first keyframe, or the timestamps jumped (a new
				// programme, a wrap): the playhead starts again here.
				rs.anchorAt, rs.anchorPTS = now, pts
				rs.segs, rs.segBytes = nil, 0
			}
			if pts >= 0 {
				rs.lastPTS = pts
			}
			rs.segs = append(rs.segs, tsSegment{at: now, pts: pts})
		}
		start = k
	}
	// Joiners start at the newest segment the playhead has reached: older
	// ones go, and the oldest go past gopLimit.
	for len(rs.segs) > 1 && (rs.played(rs.segs[1], now) || rs.segBytes > gopLimit) {
		rs.segBytes -= len(rs.segs[0].data)
		rs.segs = rs.segs[1:]
	}
	if rs.segBytes > gopLimit {
		rs.segs, rs.segBytes = nil, 0
	}
}

// played reports whether the playhead has reached a segment.
func (rs *restream) played(sg tsSegment, now time.Time) bool {
	if sg.pts < 0 || rs.anchorAt.IsZero() {
		return now.Sub(sg.at) >= joinBack
	}
	return sg.pts <= rs.anchorPTS+int64(now.Sub(rs.anchorAt).Seconds()*90000)
}

// ---- MPEG-TS, as far as finding keyframes ----

const tsPacket = 188

func tsPID(p []byte) int { return int(p[1]&0x1f)<<8 | int(p[2]) }

// tsPayload is a packet's payload, nil for none.
func tsPayload(p []byte) []byte {
	switch p[3] >> 4 & 3 {
	case 1:
		return p[4:]
	case 3:
		if n := 5 + int(p[4]); n < tsPacket {
			return p[n:]
		}
	}
	return nil
}

// tsKeyframe reports a packet starting a PES marked as a random access
// point, which ffmpeg's muxer does for video keyframes.
func tsKeyframe(p []byte) bool {
	afc := p[3] >> 4 & 3
	return p[1]&0x40 != 0 && (afc == 2 || afc == 3) && p[4] > 0 && p[5]&0x40 != 0
}

// tsPTS is the PTS (90 kHz) of the PES starting in a packet, -1 for none.
func tsPTS(p []byte) int64 {
	pl := tsPayload(p)
	if p[1]&0x40 == 0 || len(pl) < 14 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 || pl[7]&0x80 == 0 {
		return -1
	}
	b := pl[9:14]
	return int64(b[0]>>1&7)<<30 | int64(b[1])<<22 | int64(b[2]>>1)<<15 | int64(b[3])<<7 | int64(b[4]>>1)
}

// psiSection is the section starting in a packet (PAT, PMT), nil for none.
func psiSection(p []byte) []byte {
	pl := tsPayload(p)
	if p[1]&0x40 == 0 || len(pl) < 1 || 1+int(pl[0]) >= len(pl) {
		return nil
	}
	sec := pl[1+int(pl[0]):]
	if len(sec) < 3 {
		return nil
	}
	n := 3 + (int(sec[1]&0x0f)<<8 | int(sec[2]))
	if n > len(sec) {
		return nil // spread over packets; ffmpeg's never are
	}
	return sec[:n]
}

// patPMT is the PID of the first program's PMT, 0 for none.
func patPMT(p []byte) int {
	sec := psiSection(p)
	if len(sec) < 12 || sec[0] != 0x00 {
		return 0
	}
	for i := 8; i+4 <= len(sec)-4; i += 4 {
		if prog := int(sec[i])<<8 | int(sec[i+1]); prog != 0 {
			return int(sec[i+2]&0x1f)<<8 | int(sec[i+3])
		}
	}
	return 0
}

// pmtVideo is the PID of the program's video, reporting whether the
// packet is a PMT (radio has no video: 0, true).
func pmtVideo(p []byte) (int, bool) {
	sec := psiSection(p)
	if len(sec) < 16 || sec[0] != 0x02 {
		return 0, false
	}
	i := 12 + (int(sec[10]&0x0f)<<8 | int(sec[11]))
	for i+5 <= len(sec)-4 {
		typ, pid := sec[i], int(sec[i+1]&0x1f)<<8|int(sec[i+2])
		// MPEG-1/2 video, H.264, HEVC.
		if typ == 0x01 || typ == 0x02 || typ == 0x1b || typ == 0x24 {
			return pid, true
		}
		i += 5 + (int(sec[i+3]&0x0f)<<8 | int(sec[i+4]))
	}
	return 0, true
}
