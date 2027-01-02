package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"lex/internal/intro"
	"lex/internal/library"
	"lex/internal/store"
	"lex/internal/stream"
	"lex/internal/sysstats"
)

type planReq struct {
	stream.PlanRequest
	PreparedMtime *int64 `json:"preparedMtime,omitempty"`
	ItemID        int64  `json:"itemId"`
	// Live: Live TV, which doesn't touch resume positions or watched marks.
	Live bool `json:"live"`
	// Cast: the plan is for a Google Cast device the player sends the
	// title to, rather than for this browser.
	Cast *castReq `json:"cast"`
}

// castReq names the Cast device a plan is for: its capability profile
// (stream.CastProfiles) and the name the sender sees, for the dashboard.
type castReq struct {
	Profile string `json:"profile"`
	Device  string `json:"device"`
	// Stereo: this device failed on surround sound (Plan.Surround) before.
	Stereo bool `json:"stereo"`
	// profile replaces Profile, for a TV that says what it plays.
	profile *stream.CastProfile
}

func (s *Server) creditsAt(f *store.File) float64 {
	if f.Extra != "" {
		return 0
	}
	return intro.CreditsStart(s.St.DB(), f.ItemID, f)
}

func episodeCode(it *store.Item) string { return fmt.Sprintf("S%02dE%02d", it.Season, it.Episode) }

func (s *Server) displayTitle(it *store.Item) (string, string) {
	showTitle := it.ShowTitle
	// ItemForUser already joined the show. A reopened media request
	// has only the bare item and may still need to look it up.
	if it.Kind == "episode" && showTitle == "" && it.ShowID > 0 {
		if show, err := s.St.Item(it.ShowID); err == nil {
			showTitle = show.Title
		}
	}
	if it.Kind == "episode" && showTitle != "" {
		return showTitle, episodeCode(it) + " · " + it.Title
	}
	if it.Year > 0 {
		return it.Title, strconv.Itoa(it.Year)
	}
	return it.Title, ""
}

// unreadableMsg answers Play for a file ffprobe can't read. The player
// (player/errors.js) matches it to explain it and leave out Try again.
const unreadableMsg = "file can't be read (damaged or still downloading)"

func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	var req planReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u := userOf(r)
	ip := s.clientIP(r)
	res, err := s.openPlan(r.Context(), u, req, viewer{ip: ip, remote: s.isRemote(ip), token: s.token(r), client: clientName(r.UserAgent())})
	if err != nil {
		writePlanErr(w, err)
		return
	}
	plan := res.plan
	if res.wait {
		writeJSON(w, map[string]any{"plan": plan, "wait": s.slotsFor(plan.SessionID, u.IsAdmin)})
		return
	}
	writeJSON(w, map[string]any{
		"plan":     plan,
		"item":     res.item,
		"file":     fileView{File: fileForUser(res.file, u.IsAdmin), Name: filepath.Base(res.file.Path)},
		"title":    res.title,
		"subtitle": res.subtitle,
		"cached":   res.cached,
		"segments": res.segments,
	})
}

// viewer is who a plan's stream goes to.
type viewer struct {
	ip     string
	remote bool
	token  string // the login the session belongs to
	client string
	// screen: a TV this server plays on by itself (screens.go). Like a Cast
	// device, it has no cookie.
	screen bool
}

// openedPlan is a plan with its session open, or with wait set, one that
// needs a transcode slot first.
type openedPlan struct {
	plan            *stream.Plan
	wait            bool
	item            *store.Item
	file            *store.File
	title, subtitle string
	cached          bool
	segments        []intro.Segment
}

// planError is why a title can't be planned, as an HTTP status and message.
type planError struct {
	code int
	msg  string
}

func (e *planError) Error() string { return e.msg }

func writePlanErr(w http.ResponseWriter, err error) {
	if pe := (*planError)(nil); errors.As(err, &pe) {
		writeErr(w, pe.code, pe.msg)
		return
	}
	writeSessionErr(w, err)
}

// openPlan decides how to play req's title for u and opens its session.
func (s *Server) openPlan(ctx context.Context, u *store.User, req planReq, v viewer) (*openedPlan, error) {
	it, err := s.St.ItemForUser(req.ItemID, u.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, &planError{404, "not found"}
		}
		return nil, &planError{500, err.Error()}
	}
	files, err := s.St.ItemFiles(it.ID)
	// A movie's or show's local extras (trailers, featurettes, ...) play
	// through the same plan, picked by their file id.
	if req.FileID > 0 && !slices.ContainsFunc(files, func(f *store.File) bool { return f.ID == req.FileID }) {
		extras, _ := s.St.ItemExtras(it.ID)
		files = append(files, extras...)
	}
	if err != nil || len(files) == 0 {
		return nil, &planError{404, "this title has no video file"}
	}
	f := files[0]
	for _, x := range files {
		if x.ID == req.FileID {
			f = x
		}
	}
	// A prepared episode must still match the current file and viewer.
	// A conflict makes the player reload details before opening any session.
	if req.PreparedMtime != nil {
		var position float64
		if it.UserData != nil {
			position = it.UserData.Position
		}
		if f.ID != req.FileID || f.Mtime != *req.PreparedMtime || req.Start != position {
			return nil, &planError{409, "episode changed"}
		}
	}
	// An extra only plays when asked for (a show has no files of its own).
	if f.Extra != "" && f.ID != req.FileID {
		return nil, &planError{404, "this title has no video file"}
	}
	// A file added moments ago might not be probed yet: probe it now.
	if f.Info == nil {
		info, err := s.Scanner.ProbeFile(ctx, f.Path)
		if err != nil {
			s.St.SaveProbe(f.ID, nil, err.Error())
			s.Log.Errorf("probe file %d: %v", f.ID, err)
			msg := unreadableMsg
			if u.IsAdmin {
				msg += ": " + err.Error()
			}
			return nil, &planError{422, msg}
		}
		s.St.SaveProbe(f.ID, info, "")
		f.Info = info
	}
	if _, err := os.Stat(s.Cache.Resolve(f)); err != nil {
		return nil, &planError{404, "the video file is missing on the server; its drive may be disconnected"}
	}
	if req.Live != strings.HasPrefix(req.SessionID, stream.LivePrefix) {
		req.SessionID = ""
	}
	if req.SessionID == "" {
		req.SessionID = store.RandomToken(12)
		if req.Live {
			req.SessionID = stream.LivePrefix + req.SessionID
		}
	}
	ip, remote, client := v.ip, v.remote, v.client
	cfg := s.St.Config()
	var cast *stream.CastProfile
	if req.Cast != nil {
		prof, ok := stream.CastProfileFor(req.Cast.Profile)
		if req.Cast.profile != nil {
			prof = *req.Cast.profile
		}
		if !ok || req.Live {
			return nil, &planError{400, "unknown Cast device type"}
		}
		cast = &prof
		req.PlanRequest = prof.Request(req.PlanRequest, f)
		if req.Cast.Stereo {
			req.Caps.MaxChannels = 2
		}
		if !v.screen {
			client = stream.CastClient(req.Cast.Device)
		}
	}
	req.HLSCopy = s.HLS.CanCopy(f)
	plan, err := stream.Decide(cfg, f, req.PlanRequest, remote)
	if err != nil {
		return nil, &planError{422, err.Error()}
	}
	if cast != nil {
		if !v.screen {
			plan.Reasons = append([]string{cast.Reason()}, plan.Reasons...)
		}
		if plan.HLS {
			plan.Segments = stream.SegmentExt(f, stream.Params{VideoCopy: plan.VideoCopy})
			// The receiver's player needs the codecs up front.
			plan.URL = strings.Replace(plan.URL, "/hls/index.m3u8?", "/hls/master.m3u8?", 1)
		}
	}
	if v.screen {
		if plan.Method == "direct" {
			plan.Reasons = nil // the TV's player takes the file as it is
		} else {
			plan.Reasons = append([]string{"played on a TV"}, plan.Reasons...)
		}
	}
	// Every transcode slot is taken by someone else: say so now, rather
	// than let the stream request fail, and leave the session unopened
	// until the player plans again (slots.go).
	if plan.Method == "transcode" && s.Sess.Slots.Busy(plan.SessionID, cfg.MaxTranscodes) {
		s.Log.Infof("play: %s waits for a transcode slot (%d in use)", u.Name, len(s.Sess.Slots.Owners()))
		return &openedPlan{plan: plan, wait: true}, nil
	}
	title, sub := s.displayTitle(it)
	if f.Extra != "" {
		sub = extraName(f)
	}
	video := f.Info.Video()
	vin, ain := "", ""
	if video != nil {
		vin = fmt.Sprintf("%s %dx%d", strings.ToUpper(video.Codec), video.Width, video.Height)
		if video.HDR != "" {
			vin += " " + video.HDR
		}
	}
	if a := f.Info.StreamByIndex(plan.Audio); a != nil {
		ain = audioIn(a)
	}
	segments := []intro.Segment{}
	var credits float64
	if f.Extra == "" {
		segments = s.segments(it.ID)
		credits = intro.CreditsFromSegments(segments, f)
	}
	cached := s.Cache.IsCached(f.ID)
	if s.Copies != nil {
		s.Copies.Yield()
	}
	session, err := s.Sess.Open(&stream.Session{
		Cached: cached, HLS: plan.HLS, File: f,
		ID: plan.SessionID, UserID: u.ID, UserName: u.Name, ItemID: it.ID, FileID: f.ID, Title: title, Subtitle: sub,
		Method: plan.Method, Reasons: plan.Reasons, VideoIn: vin, AudioIn: ain, VideoOut: plan.VideoOut, AudioOut: plan.AudioOut,
		Container: stream.ContainerKey(f.Path), SrcBitrate: int(f.Info.Bitrate / 1000), OutBitrate: plan.Bitrate,
		Client: client, Cast: cast != nil || v.screen, Screen: v.screen, IP: ip, Remote: remote, Duration: f.Info.Duration, Position: req.Start,
		CreditsAt: credits,
		AuthToken: v.token, Extra: f.Extra != "",
	})
	if err != nil {
		return nil, err
	}
	if f.Extra == "" {
		s.cacheAround(it, f, u.ID, session.Ended())
		s.Trick.Prioritize(f.ID)
	}
	s.prefetchSubs(f, session.Ended())
	// The receiver of a native HLS player or a Cast device has no cookie:
	// its URLs carry the session's stream key.
	if plan.HLS || cast != nil || v.screen {
		plan.URL += "&k=" + s.Sess.StreamKey(plan.SessionID)
	}
	s.Log.Infof("play: %s — %s %s via %s%s %v at %s (%s, %s)", u.Name, title, sub, plan.Method, map[bool]string{true: " (HLS)"}[plan.HLS], plan.Reasons, stream.Clock(req.Start), client, ip)
	return &openedPlan{plan: plan, item: it, file: f, title: title, subtitle: sub, cached: cached, segments: segments}, nil
}

// audioIn names a file's audio track for the dashboard.
func audioIn(a *store.Stream) string {
	s := fmt.Sprintf("%s %dch", strings.ToUpper(a.Codec), a.Channels)
	if a.Language != "" {
		s += " " + a.Language
	}
	return s
}

// lowBuffer is how few seconds of buffered video count as a stream running
// short.
const lowBuffer = 5

// streamSlow reports whether a playing stream is struggling: the player is
// buffering or nearly out, the server waits on the disk for it, or its
// conversion runs slower than real time.
func streamSlow(cs stream.ClientStats, paused bool, diskWait float64, job *stream.Progress) bool {
	switch {
	case cs.Buffering, diskWait >= 0.3:
		return true
	case !paused && cs.BufferAhead < lowBuffer:
		return true
	case job != nil && !job.Exited && !job.Throttled && job.Speed > 0 && job.Speed < 0.95:
		return true
	}
	return false
}

func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string             `json:"sessionId"`
		FileID    int64              `json:"fileId"`
		Method    string             `json:"method"`
		Position  float64            `json:"position"`
		Paused    bool               `json:"paused"`
		Stats     stream.ClientStats `json:"stats"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	sess, err := s.Sess.Heartbeat(req.SessionID, userOf(r).ID, req.Position, req.Paused, req.Stats)
	// The server restarted while the player had the rest of the file
	// buffered, so no media request re-opened the session: re-open it here,
	// as a media request would, so progress keeps being saved.
	if errors.Is(err, stream.ErrUnknownSession) && req.SessionID != "" && req.FileID > 0 {
		if f, ferr := s.accessibleFile(userOf(r), req.FileID); ferr == nil {
			method := req.Method
			if method != "remux" && method != "transcode" {
				method = "direct"
			}
			if _, oerr := s.sessionFor(r, f, req.SessionID, method); oerr == nil {
				sess, err = s.Sess.Heartbeat(req.SessionID, userOf(r).ID, req.Position, req.Paused, req.Stats)
			}
		}
	}
	if errors.Is(err, stream.ErrStopped) {
		writeErr(w, http.StatusGone, err.Error())
		return
	}
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	rate, diskWait := sess.Rate, sess.DiskWait
	resp := map[string]any{"ok": true, "serverRate": rate, "diskWait": diskWait}
	job := sess.Job
	if job != nil {
		resp["job"] = job
	}
	// What's overloading the host, if anything, so the player can say why
	// it's buffering instead of blaming the viewer's connection. Only while
	// this stream itself is struggling: a host that's busy but keeps this
	// player fed isn't news to the viewer.
	slow := streamSlow(req.Stats, req.Paused, diskWait, job)
	if s.Stats != nil && (slow || userOf(r).IsAdmin) {
		snap := s.Stats.Snapshot()
		if slow {
			// High I/O wait may be another drive's: judge the disk by the one
			// this stream reads from (the SSD cache copy or the original).
			dev := ""
			if sess.File != nil {
				dev = sysstats.Device(s.Cache.Peek(sess.File))
			}
			if strains := snap.StrainsReading(dev); len(strains) > 0 {
				resp["host"] = strains
			}
		}
		// Admins see the server's load in stats for nerds.
		if userOf(r).IsAdmin {
			resp["load"] = map[string]any{"cpu": snap.Now.CPU, "iowait": snap.Now.IOWait, "memAvail": snap.MemAvail, "swapIO": snap.Now.SwapIO}
		}
	}
	writeJSON(w, resp)
}

// playerEvents are the events the player may log (playbackEvent); the
// ones that mean something went wrong are warnings.
var playerEvents = map[string]bool{
	"seek": false, "resumed": false,
	"waiting": true, "stall": true, "retry": true, "buffer": true, "discarded": true, "rebuild": true, "fallback": true, "error": true,
}

// playbackEvent writes what the player saw (seeks outside the buffer,
// stalls, fallbacks, errors) to the log next to the session's play and
// ended lines, since the server can't see inside the browser.
func (s *Server) playbackEvent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"sessionId"`
		Event     string `json:"event"`
		Detail    string `json:"detail"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	warn, known := playerEvents[req.Event]
	if !known {
		writeErr(w, 400, "unknown event")
		return
	}
	u := userOf(r)
	sess, ok := s.Sess.EventAllowed(req.SessionID, u.ID)
	if sess == nil {
		writeErr(w, 404, "unknown session")
		return
	}
	if ok {
		detail := strings.Map(func(c rune) rune {
			if c < 0x20 || c == 0x7f {
				return ' '
			}
			return c
		}, req.Detail)
		if len(detail) > 500 {
			detail = detail[:500]
		}
		logf := s.Log.Infof
		if warn {
			logf = s.Log.Warnf
		}
		// Problems carry the server's side too: whether this stream was
		// waiting on the disk, and the host's load right then.
		if warn {
			_, diskWait := s.Sess.Health(sess)
			detail += fmt.Sprintf(" · server: file reads %.0f%% of serving time", diskWait*100)
			if s.Stats != nil {
				detail += ", " + s.Stats.Snapshot().Summary()
			}
		}
		logf("player: %s — %s (%s, %s): %s %s", u.Name, sess.Title, sess.Method, sess.Client, req.Event, detail)
	}
	writeJSON(w, map[string]bool{"ok": true, "logged": ok})
}

func (s *Server) stopPlayback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string  `json:"sessionId"`
		Position  float64 `json:"position"`
	}
	// sendBeacon posts text/plain; parse regardless of content type.
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u := userOf(r)
	if sess := s.Sess.Get(req.SessionID); sess != nil && sess.UserID == u.ID && req.Position > 0 {
		s.Sess.Heartbeat(req.SessionID, u.ID, req.Position, true, sess.Client_)
	}
	s.Sess.Stop(req.SessionID, u.ID)
	writeJSON(w, map[string]bool{"ok": true})
}

// writeSessionErr answers a request whose play session can't be used: 410
// once an admin stopped it (the player shows the message and stays stopped),
// 403 when it belongs to someone else.
func writeSessionErr(w http.ResponseWriter, err error) {
	if errors.Is(err, stream.ErrStopped) {
		writeErr(w, http.StatusGone, err.Error())
		return
	}
	writeErr(w, 403, err.Error())
}

// sessionFor finds the play session for a media request, creating a minimal
// one if the server restarted mid-playback. A session an admin stopped stays
// stopped (stream.ErrStopped).
func (s *Server) sessionFor(r *http.Request, f *store.File, sid, method string) (*stream.Session, error) {
	u := userOf(r)
	if sid == "" {
		sid = "anon-" + strconv.FormatInt(f.ID, 10) + "-" + strconv.FormatInt(u.ID, 10)
	}
	if sess, err := s.Sess.Find(sid, u.ID, f.ID); err != nil || sess != nil {
		return sess, err
	}
	it, _ := s.St.Item(f.ItemID)
	title := filepath.Base(f.Path)
	if it != nil {
		title, _ = s.displayTitle(it)
	}
	ip := s.clientIP(r)
	return s.Sess.Open(&stream.Session{ID: sid, UserID: u.ID, UserName: u.Name, ItemID: f.ItemID, FileID: f.ID, Title: title,
		Method: method, Client: clientName(r.UserAgent()), IP: ip, Remote: s.isRemote(ip), Duration: f.Duration,
		CreditsAt: s.creditsAt(f), Extra: f.Extra != "", File: f})
}

type countingWriter struct {
	http.ResponseWriter
	w io.Writer // writes go here when set (e.g. a timed ResponseWriter)
	n func(int)
}

func (c *countingWriter) Write(b []byte) (int, error) {
	var w io.Writer = c.ResponseWriter
	if c.w != nil {
		w = c.w
	}
	n, err := w.Write(b)
	c.n(n)
	return n, err
}

var directTypes = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".mkv": "video/x-matroska",
}

func (s *Server) direct(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	if stream.OverRemoteLimit(s.St.Config(), f.Info, s.remote(r)) {
		writeErr(w, 403, "this file is over the remote streaming limit")
		return
	}
	// The cached copy, or as much of it as is copied so far.
	fh, err := s.Cache.OpenPlayback(f)
	if err != nil {
		writeErr(w, 404, "file missing on disk")
		return
	}
	defer fh.Close()
	// A copy to the SSD in progress follows where playback reads.
	if off, n, ok := rangeStart(r.Header.Get("Range")); ok {
		s.Cache.Reading(f, off, n)
	}
	// The player's own remux reads the file here too (via=remux): a session
	// re-opened after a server restart should say so.
	method := "direct"
	if r.URL.Query().Get("via") == "remux" {
		method = "remux"
	}
	sess, err := s.sessionFor(r, f, r.URL.Query().Get("sid"), method)
	if err != nil {
		writeSessionErr(w, err)
		return
	}
	s.Sess.Touch(sess, 1)
	defer s.Sess.Touch(sess, -1)
	// A play link (/direct/{name}) is an outside player that reports no
	// position: estimate it from what it reads (stream/estimate.go).
	sent := func(int) {}
	if r.PathValue("name") != "" && r.Method == "GET" && f.Info != nil {
		off, _, ok := rangeStart(r.Header.Get("Range"))
		if ok || r.Header.Get("Range") == "" {
			sent = s.Sess.ExternalRead(sess, off, f.Size, f.Info.Duration)
		}
	}
	if ct, ok := directTypes[strings.ToLower(filepath.Ext(f.Path))]; ok {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, no-transform")
	cw := &countingWriter{ResponseWriter: w, w: sess.NetWriter(w), n: func(n int) { s.Sess.AddBytes(sess, n); sent(n) }}
	// Timed, so the player can tell a slow disk from a slow connection.
	src := sess.DiskReader(fh)
	// An admin Stop ends the session: cut this response off too, so the
	// browser can't keep playing from the open connection. The deadline
	// fails a write blocked on a full socket; endedReader stops the copy.
	if ended := sess.Ended(); ended != nil {
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case <-ended:
				// Not if the response finished meanwhile: the deadline
				// would fail the connection's next keep-alive request.
				select {
				case <-done:
				default:
					_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
				}
			case <-done:
			}
		}()
		http.ServeContent(cw, r, "", fh.ModTime(), &endedReader{ReadSeeker: src, ended: ended})
		return
	}
	http.ServeContent(cw, r, "", fh.ModTime(), src)
}

// rangeStart is where a single "bytes=a-b" (or "bytes=a-") range starts and
// how long it is (-1: to the end). Suffix and multi-part ranges are ignored.
func rangeStart(h string) (off, length int64, ok bool) {
	spec, found := strings.CutPrefix(h, "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, _ := strings.Cut(spec, "-")
	off, err := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	if err != nil || off < 0 {
		return 0, 0, false
	}
	if b = strings.TrimSpace(b); b == "" {
		return off, -1, true
	}
	end, err := strconv.ParseInt(b, 10, 64)
	if err != nil || end < off {
		return 0, 0, false
	}
	return off, end - off + 1, true
}

// endedReader fails reads once its session has ended.
type endedReader struct {
	io.ReadSeeker
	ended <-chan struct{}
}

func (e *endedReader) Read(b []byte) (int, error) {
	select {
	case <-e.ended:
		return 0, stream.ErrStopped
	default:
		return e.ReadSeeker.Read(b)
	}
}

// streamFile runs ffmpeg and pipes fragmented MP4 to the client. Backpressure
// is natural: when the player stops reading (buffer full), the socket fills,
// ffmpeg blocks on the pipe and uses no CPU.
func (s *Server) streamFile(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	cfg := s.St.Config()
	p := stream.ParseParams(f.ID, r.URL.Query())
	stream.LimitParams(&p, cfg, f.Info, s.remote(r))
	if !p.VideoCopy && !cfg.EnableTranscode {
		writeErr(w, 403, "transcoding is disabled")
		return
	}
	if !cfg.EnableRemux && !cfg.EnableTranscode {
		writeErr(w, 403, "repackaging videos is turned off on this server")
		return
	}
	if p.Duration(f) > 0 && p.Start >= p.Duration(f) {
		writeErr(w, 416, "start past end of file")
		return
	}
	p.HW = cfg.HWDecode && s.FF.HEVCHWDecode
	p.Input = s.Cache.Resolve(f)
	args, err := stream.BuildArgs(cfg, s.FF, f, p)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if stream.HWEncode(cfg, p) && !s.FF.V4L2Device {
		// Encoder configured but the device is gone (e.g. after a reboot
		// with the codec blacklisted): fall back to software.
		cfg.VideoEncoder = "libx264"
		args, _ = stream.BuildArgs(cfg, s.FF, f, p)
	}
	method := "remux"
	if !p.VideoCopy {
		method = "transcode"
	}
	sess, err := s.sessionFor(r, f, p.SessionID, method)
	if err != nil {
		writeSessionErr(w, err)
		return
	}
	s.Sess.Touch(sess, 1)
	defer s.Sess.Touch(sess, -1)
	var job *stream.Job
	stop := func() {
		if job != nil {
			job.Stdout.Close()
			job.Stop()
			s.Sess.DetachJob(sess, job)
		}
	}
	defer stop()

	buf := make([]byte, cfg.StreamBufferKB*1024)
	// start runs ffmpeg and waits for the first bytes before a 200 is
	// committed to, so its start-up errors can be reported properly and a
	// failed attempt repeated differently. ok is false once it answered.
	start := func() (n int, incomplete bool, rerr error, ok bool) {
		if job != nil {
			// AttachJob stops it and waits for its transcode slot, which
			// the retry needs: don't detach it here.
			job.Stdout.Close()
		}
		j, err := s.Sess.AttachJob(sess, cfg.MaxTranscodes, !p.VideoCopy, func() (*stream.Job, error) {
			return stream.StartJob(s.FF.Path, args, p, cfg.FFmpegNice)
		})
		if job = j; err != nil {
			if errors.Is(err, stream.ErrLimit) || errors.Is(err, stream.ErrRemuxLimit) {
				writeErr(w, 503, err.Error())
				return 0, false, nil, false
			}
			s.Log.Errorf("ffmpeg start for file %d: %v", f.ID, err)
			writeErr(w, 500, "couldn't start converting the video; the server log has the details")
			return 0, false, nil, false
		}
		s.Log.Debugf("ffmpeg %s | %s", strings.Join(args.Args, " "), strings.Join(args.Stage2, " "))
		// Stop ffmpeg as soon as the client goes away.
		go func() {
			select {
			case <-r.Context().Done():
				j.Stop()
			case <-j.Done():
			}
		}()
		n, incomplete, rerr = stream.ReadHead(j.Stdout, buf[:min(len(buf), 4096)])
		return n, incomplete, rerr, true
	}
	n, incomplete, rerr, ok := start()
	// Each retry changes one parameter for good, so there are at most two.
	for ok && (n == 0 || incomplete) && r.Context().Err() == nil {
		<-job.Done()
		tail := strings.TrimSpace(job.StderrTail())
		if noAudio := incomplete || (len(args.Stage2) > 0 && stream.NoAudioFound(tail)); noAudio && p.Audio >= 0 && !p.Silence {
			// The audio track ended before this point.
			s.Log.Infof("no audio from %.0f s on in %s; sending silence", p.Start, filepath.Base(f.Path))
			p.Silence = true
		} else if n == 0 && p.HW {
			s.Log.Warnf("hardware decoding failed for %s (%s); retrying in software", filepath.Base(f.Path), tail)
			p.HW = false
		} else {
			break
		}
		args, _ = stream.BuildArgs(cfg, s.FF, f, p)
		n, incomplete, rerr, ok = start()
	}
	if !ok {
		return
	}
	if n == 0 || incomplete {
		<-job.Done()
		msg := ffmpegMsg(job.StderrTail(), rerr)
		if r.Context().Err() == nil {
			s.Log.Errorf("ffmpeg failed for %s: %s", filepath.Base(f.Path), msg)
			writeErr(w, 500, "converting the video failed; the server log has the details")
		}
		return
	}
	h := w.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-Start-Time", strconv.FormatFloat(p.Start, 'f', 3, 64))
	if p.Silence {
		h.Set("X-Lex-Silence", "1")
	}
	w.WriteHeader(200)
	flusher, _ := w.(http.Flusher)
	rc := http.NewResponseController(w)
	write := func(b []byte) bool {
		// A client that stops reading for too long is gone.
		rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))
		if _, err := w.Write(b); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		s.Sess.AddBytes(sess, len(b))
		return true
	}
	if !write(buf[:n]) {
		return
	}
	paced := time.Now()
	for {
		n, err := job.Stdout.Read(buf)
		if n > 0 && !write(buf[:n]) {
			return
		}
		// Pause ffmpeg when it's far ahead of the player (stream/pace.go);
		// the session tick continues it.
		if time.Since(paced) > 250*time.Millisecond {
			paced = time.Now()
			s.Sess.Pace(sess)
		}
		if err != nil {
			break
		}
	}
	<-job.Done()
	if pr := job.Progress(); pr.Error != "" && r.Context().Err() == nil {
		s.Log.Warnf("ffmpeg exited with error for %s: %s %s", filepath.Base(f.Path), pr.Error, job.StderrTail())
	}
}

func (s *Server) subtitle(w http.ResponseWriter, r *http.Request) {
	f, ok := s.pathFile(w, r)
	if !ok {
		return
	}
	raw := r.PathValue("idx")
	wantASS := strings.HasSuffix(raw, ".ass")
	wantSup := strings.HasSuffix(raw, ".sup")
	idx, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(raw, ".vtt"), ".ass"), ".sup"))
	if err != nil {
		writeErr(w, 400, "bad index")
		return
	}
	if wantSup {
		s.serveSup(w, r, f, idx)
		return
	}
	var p string
	var partial []byte
	format := "vtt"
	if wantASS {
		format = "ass"
	}
	switch {
	case idx < library.ExternalSubBase:
		// Embedded: may still be extracting; then send what's ready and let
		// the player come back for the rest.
		p, partial, err = s.Subs.Serve(r.Context(), f, idx, format, 3*time.Second)
	case wantASS:
		p, err = s.Subs.GetASS(r.Context(), f, idx)
	case idx >= store.DownloadedSubBase:
		var d *store.DownloadedSub
		if d, err = s.downloadedSub(f, idx); err == nil {
			p, err = s.Subs.GetFile(r.Context(), f, idx, d.Path)
		}
	default:
		p, err = s.Subs.Get(r.Context(), f, idx)
	}
	if err != nil {
		if r.Context().Err() == nil {
			s.Log.Errorf("subtitle file %d/%d: %v", f.ID, idx, err)
			writeErr(w, 500, "couldn't read the subtitles in this file; the server log has the details")
		}
		return
	}
	if wantASS {
		w.Header().Set("Content-Type", "text/x-ssa; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	}
	if partial != nil {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Lex-Partial", "1")
		w.Write(partial)
		return
	}
	if stream.IsExternal(idx) {
		// Sidecars can be edited in place while the URL stays the same:
		// revalidate (cheap, by Last-Modified of the cached conversion).
		w.Header().Set("Cache-Control", "private, no-cache")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	s.serveCompressible(w, r, p)
}

// serveSup sends an embedded PGS track for the player to draw: what has
// been copied out so far while that's still running (X-Lex-Partial), then
// the whole file.
func (s *Server) serveSup(w http.ResponseWriter, r *http.Request, f *store.File, idx int) {
	p, data, partial, err := s.Subs.ServeSup(r.Context(), f, idx, 3*time.Second)
	if err != nil {
		if r.Context().Err() == nil {
			s.Log.Errorf("subtitle file %d/%d: %v", f.ID, idx, err)
			writeErr(w, 500, "couldn't read the subtitles in this file; the server log has the details")
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	switch {
	case partial:
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Lex-Partial", "1")
		w.Write(data)
	case p == "":
		// The track has no subtitles at all.
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.WriteHeader(200)
	default:
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, p)
	}
}

// prefetchSubs extracts the file's embedded text subtitles in the
// background so they're ready when turned on. That reads the whole file, so
// while it's going to the SSD cache the extraction waits for the copy and
// then reads the copy: three readers (playback, the copy and ffmpeg) on one
// hard drive make it seek constantly and playback stall. Subtitles turned
// on meanwhile are still extracted at once (Subs.Serve).
func (s *Server) prefetchSubs(f *store.File, ended <-chan struct{}) {
	s.subsAfterCacheMu.Lock()
	select {
	case <-ended:
		s.subsAfterCacheMu.Unlock()
		return
	default:
	}
	if s.Cache != nil && s.Cache.Pending(f.ID) {
		if s.subsAfterCache == nil {
			s.subsAfterCache = map[int64]bool{}
		}
		s.subsAfterCache[f.ID] = true
		s.subsAfterCacheMu.Unlock()
		return
	}
	s.subsAfterCacheMu.Unlock()
	s.Subs.Prefetch(f)
}

// PreviewEnded drops the deferred subtitle read along with the copy.
// A play link can be reading the same file without having requested a copy.
func (s *Server) PreviewEnded(fileID int64, ended <-chan struct{}) {
	s.subsAfterCacheMu.Lock()
	defer s.subsAfterCacheMu.Unlock()
	if _, playing := s.Sess.Playing(fileID); !playing && s.Cache.CancelPreview(fileID, ended) {
		delete(s.subsAfterCache, fileID)
	}
}

// FileCached is called by the SSD cache when a file's copy is complete: a
// subtitle prefetch put off for it runs now, from the copy.
func (s *Server) FileCached(fileID int64) {
	s.subsAfterCacheMu.Lock()
	want := s.subsAfterCache[fileID]
	delete(s.subsAfterCache, fileID)
	s.subsAfterCacheMu.Unlock()
	if !want {
		return
	}
	if f, err := s.St.File(fileID); err == nil {
		s.Subs.Prefetch(f)
	}
}

// cacheAround queues the file being played, and the next few episodes, for
// the SSD cache.
func (s *Server) cacheAround(it *store.Item, f *store.File, uid int64, ended <-chan struct{}) {
	cfg := s.St.Config()
	if !cfg.CacheEnabled {
		return
	}
	if cfg.CacheOnPlay {
		s.Cache.RequestPlayback(f, ended)
	}
	if it.Kind != "episode" || cfg.CachePrefetch <= 0 {
		return
	}
	// Not while Play waits: queuing an episode looks at it on its hard
	// drive, which may be asleep while this one plays from the SSD.
	go s.cacheNext(it, uid, cfg.CachePrefetch)
}

// cacheNext queues the n episodes after it for the SSD cache.
func (s *Server) cacheNext(it *store.Item, uid int64, n int) {
	eps, err := s.St.ShowEpisodes(it.ShowID, uid)
	if err != nil {
		return
	}
	for i, e := range eps {
		if e.ID != it.ID {
			continue
		}
		for j := i + 1; j < len(eps) && j <= i+n; j++ {
			if files, err := s.St.ItemFiles(eps[j].ID); err == nil && len(files) > 0 {
				s.Cache.Request(files[0], "next episode")
			}
		}
		break
	}
}
