package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"lex/internal/screens"
	"lex/internal/store"
	"lex/internal/stream"
)

// Playing on a TV: the server finds the TVs on its network, plays a title on
// one and saves the progress itself (internal/screens). The page that asked
// is only a remote control, and can be closed.

const (
	screenScan     = 2500 * time.Millisecond // how long a search listens
	screenScanKeep = time.Minute             // how long its result is used
	screenBeat     = 5 * time.Second         // how often progress is saved
	// A TV has managed what it plays after this many seconds of it.
	screenProof = 5
	// unattendedMax is how many episodes start by themselves in a row
	// before someone has to pick up the remote (screens_asking.go).
	unattendedMax = 4
	// screenErrorKeep is how long a failed play stays to be read.
	screenErrorKeep = 2 * time.Minute
)

// screenPlays is what this server plays on TVs.
type screenPlays struct {
	scanMu  sync.Mutex // one search at a time
	startMu sync.Mutex // one start at a time

	mu      sync.Mutex
	found   []screens.Device
	foundAt time.Time
	plays   map[string]*screenPlay // by device id
}

// mayPlayOnTV says whether u may use the TVs. Listening on this machine
// alone, the server is out of their reach.
func (s *Server) mayPlayOnTV(u *store.User) bool {
	if host, _, err := net.SplitHostPort(s.ListenAddr); err == nil {
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
			return false
		}
	}
	c := s.St.Config()
	return c.PlayOnTV == "everyone" || (c.PlayOnTV == "admins" && u.IsAdmin)
}

func (s *Server) screensAllowed(w http.ResponseWriter, r *http.Request) bool {
	if s.mayPlayOnTV(userOf(r)) {
		return true
	}
	writeErr(w, 403, "playing on a TV isn't available to you on this server")
	return false
}

// findScreens returns the TVs on the network, searching unless it just did,
// those added by address and those played on before, which may be asleep.
func (s *Server) findScreens(fresh bool) []screens.Device {
	return s.withSeen(screens.Merge(s.searchScreens(fresh), s.addedScreens()))
}

// knownScreens are the TVs known without a search, however long ago they were
// found. One that moved is searched for once it doesn't answer.
func (s *Server) knownScreens() []screens.Device {
	s.screens.mu.Lock()
	found := s.screens.found
	s.screens.mu.Unlock()
	return s.withSeen(screens.Merge(found, s.addedScreens()))
}

func (s *Server) searchScreens(fresh bool) []screens.Device {
	p := &s.screens
	asked := time.Now()
	p.scanMu.Lock()
	defer p.scanMu.Unlock()
	p.mu.Lock()
	found, at := p.found, p.foundAt
	p.mu.Unlock()
	// A search that ran while this one waited is fresh enough.
	if at.After(asked) || (!fresh && len(found) > 0 && time.Since(at) < screenScanKeep) {
		return found
	}
	ctx, cancel := context.WithTimeout(context.Background(), screenScan)
	defer cancel()
	found = screens.Discover(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	// A TV that is playing may be too busy to answer.
	for _, x := range p.plays {
		if !x.dev.Added && !slices.ContainsFunc(found, func(d screens.Device) bool { return d.ID == x.dev.ID }) {
			found = append(found, x.dev)
		}
	}
	p.found, p.foundAt = found, time.Now()
	return found
}

func (s *Server) listScreens(w http.ResponseWriter, r *http.Request) {
	if !s.screensAllowed(w, r) {
		return
	}
	writeJSON(w, map[string]any{"screens": nonNil(s.findScreens(r.URL.Query().Get("fresh") == "1"))})
}

// screenPlayView is a play as its remote control sees it.
type screenPlayView struct {
	Screen   screens.Device `json:"screen"`
	ItemID   int64          `json:"itemId"`
	Title    string         `json:"title"`
	Subtitle string         `json:"subtitle"`
	// State is starting, waiting (the TV may be asking whether to allow
	// this), playing, paused, buffering, asking (the title is over, and only
	// "next" goes on) or failed (see Error).
	State    string  `json:"state"`
	Error    string  `json:"error,omitempty"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	// Tracks are the subtitles to choose from here, and Track the index of
	// the one shown, or -1. Empty when they can only be chosen on the TV.
	Tracks []store.Stream `json:"tracks"`
	Track  int            `json:"track"`
	// Unavailable are the indexes of the Tracks that can't be shown, because
	// that takes converting the video and transcoding is off.
	Unavailable []int `json:"unavailable"`
	screenExtras
}

func (s *Server) playingScreens(w http.ResponseWriter, r *http.Request) {
	out := []screenPlayView{}
	uid := userOf(r).ID
	s.screens.mu.Lock()
	plays := make([]*screenPlay, 0, len(s.screens.plays))
	for _, p := range s.screens.plays {
		if p.user == uid {
			plays = append(plays, p)
		}
	}
	s.screens.mu.Unlock()
	for _, p := range plays {
		out = append(out, p.view())
	}
	slices.SortFunc(out, func(a, b screenPlayView) int { return strings.Compare(a.Screen.Name, b.Screen.Name) })
	writeJSON(w, map[string]any{"playing": out})
}

// screenReq asks for a title on a TV.
type screenReq struct {
	ItemID   int64   `json:"itemId"`
	FileID   int64   `json:"fileId"`
	Start    float64 `json:"start"`
	Subtitle int     `json:"subtitle"` // stream index, -1 = none
	// Audio is the index of the audio track to play. Without it the language
	// below picks one.
	Audio *int `json:"audio,omitempty"`
	// Paused: only show the picture at Start, for now.
	Paused bool `json:"paused,omitempty"`
	// The viewer's preferences, which also apply to the next episodes.
	AudioLang    string `json:"audioLang"`
	VoiceBoost   bool   `json:"voiceBoost"`
	Autoplay     bool   `json:"autoplay"`
	HideSpoilers bool   `json:"hideSpoilers"`
	SkipIntro    bool   `json:"autoSkipIntro"`
	SkipCredits  bool   `json:"autoSkipCredits"`
	// Queue is what plays after this title, in order: the rest of a shuffle,
	// a playlist or a collection. Without one (null) an episode leads to the
	// next of its show.
	Queue []int64 `json:"queue,omitempty"`
	// Replace: go ahead although the TV is showing something else.
	Replace bool `json:"replace"`
}

func (s *Server) playOnScreen(w http.ResponseWriter, r *http.Request) {
	if !s.screensAllowed(w, r) {
		return
	}
	var req screenReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	u := userOf(r)
	if _, err := s.St.ItemForUser(req.ItemID, u.ID); err != nil {
		notFoundOr500(w, err)
		return
	}
	id := r.PathValue("id")
	is := func(d screens.Device) bool { return d.ID == id }
	list := s.knownScreens()
	i := slices.IndexFunc(list, is)
	if i < 0 {
		list = s.findScreens(true)
		if i = slices.IndexFunc(list, is); i < 0 {
			writeErr(w, 404, "that TV isn't answering. Is it on?")
			return
		}
	}
	p := &screenPlay{s: s, dev: list[i], user: u.ID, token: s.token(r), key: rand.Text(), req: req, screenRemote: screenRemote{audio: -1, inside: -1, hold: req.Paused}, state: "starting",
		signal: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{})}
	s.screens.startMu.Lock()
	defer s.screens.startMu.Unlock()
	s.screens.mu.Lock()
	old := s.screens.plays[id]
	s.screens.mu.Unlock()
	busy, idle := "", old == nil || old.over() || old.asking()
	if !idle && old.user != u.ID {
		busy = "something from Lex"
	}
	conn, err := screens.DialAwake(p.dev, p.push)
	if err != nil {
		// It may have a new address or key since the last search.
		list = s.findScreens(true)
		if i = slices.IndexFunc(list, is); i >= 0 && list[i] != p.dev {
			p.dev = list[i]
			conn, err = screens.Dial(p.dev, p.push)
		}
	}
	if err != nil {
		s.Log.Warnf("tv: %s: %v", p.dev.Name, err)
		if p.dev.Added && errors.Is(err, screens.ErrKey) {
			writeErr(w, 502, p.dev.Name+" identifies itself differently than when it was added. If its player was reinstalled, an admin can add the address again")
			return
		}
		writeErr(w, 502, "couldn't connect to "+p.dev.Name)
		return
	}
	if idle {
		busy = conn.Busy()
	}
	if busy != "" && !req.Replace {
		conn.Close()
		writeErrJSON(w, 409, map[string]any{"error": p.dev.Name + " is showing " + busy, "code": "busy", "app": busy})
		return
	}
	if old != nil {
		old.end(false)
	}
	p.conn = conn
	s.sawScreen(p.dev)
	s.screens.mu.Lock()
	if s.screens.plays == nil {
		s.screens.plays = map[string]*screenPlay{}
	}
	s.screens.plays[id] = p
	s.screens.mu.Unlock()
	go p.run()
	writeJSON(w, p.view())
}

func (s *Server) controlScreen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		// Action is pause, resume, seek (to Value seconds), subtitle (Value
		// is the track's index, or -1), audio (likewise), next, volume (0 to
		// 1), mute (1 or 0) or stop.
		Action string  `json:"action"`
		Value  float64 `json:"value"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	s.screens.mu.Lock()
	p := s.screens.plays[r.PathValue("id")]
	s.screens.mu.Unlock()
	if p == nil || p.user != userOf(r).ID {
		writeErr(w, 404, "nothing is playing there")
		return
	}
	var err error
	switch req.Action {
	case "pause", "resume", "seek", "subtitle", "audio", "next", "volume", "mute":
		err = p.control(req.Action, req.Value)
	case "stop":
		p.end(true)
		s.dropScreen(p)
	default:
		writeErr(w, 400, "unknown action")
		return
	}
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, p.view())
}

func (s *Server) dropScreen(p *screenPlay) {
	s.screens.mu.Lock()
	defer s.screens.mu.Unlock()
	if s.screens.plays[p.dev.ID] == p {
		delete(s.screens.plays, p.dev.ID)
	}
}

// StopScreens ends everything playing on TVs, saving where it was: they
// can't go on without this server.
func (s *Server) StopScreens() {
	s.screens.mu.Lock()
	plays := s.screens.plays
	s.screens.plays = nil
	s.screens.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range plays {
		wg.Go(func() { p.end(true) })
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// screenPlay is one TV playing a title, and those after it.
type screenPlay struct {
	s     *Server
	dev   screens.Device
	user  int64
	token string // the login that started it; signing out ends it
	key   string // opens screenFile and screenArt to the TV

	signal chan struct{} // reports are waiting
	quit   chan struct{} // closed to end the play
	done   chan struct{} // closed once it ended
	once   sync.Once
	give   bool // on quit: stop the TV's player too

	mu      sync.Mutex
	conn    screens.Conn
	req     screenReq // the title being played, and from where
	reports []screens.Status
	cur     *openedPlan
	tracks  []store.Stream
	state   string
	err     string
	pos     float64
	posAt   time.Time
	stopped bool // an admin stopped it, or the TV didn't allow it
	reload  bool // play again from here: subtitles have to be burned in
	alone   int  // titles since anyone used the remote
	screenRemote
}

// push takes a report from the TV; it doesn't block.
func (p *screenPlay) push(st screens.Status) {
	p.mu.Lock()
	// Nobody reads the reports until the title plays.
	switch {
	case st.State == screens.Waiting:
		if p.state == "starting" && len(p.reports) == 0 {
			p.state = "waiting"
		}
	case p.state == "waiting":
		p.state = "starting"
		fallthrough
	default:
		p.reports = append(p.reports, st)
	}
	p.mu.Unlock()
	p.wake()
}

func (p *screenPlay) wake() {
	select {
	case p.signal <- struct{}{}:
	default:
	}
}

func (p *screenPlay) over() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *screenPlay) quitting() bool {
	select {
	case <-p.quit:
		return true
	default:
		return false
	}
}

// end stops the play and waits for it. give returns the screen to the TV;
// without it, something else is about to play there.
func (p *screenPlay) end(give bool) {
	p.once.Do(func() {
		p.mu.Lock()
		p.give = give
		// Only after a few seconds is it known that the TV asks.
		asking := p.state == "waiting" || p.state == "starting" && p.dev.Kind == screens.FCast
		conn := p.conn
		p.mu.Unlock()
		close(p.quit)
		if asking {
			// Nobody has to answer any more. A player may keep asking when
			// a sender only hangs up.
			conn.Stop()
			conn.Close()
		}
	})
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		// Waiting for the TV: cut that short.
		p.connection().Close()
		<-p.done
	}
}

func (p *screenPlay) connection() screens.Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conn
}

// position is where the TV is now, going on from its last report.
func (p *screenPlay) positionLocked() float64 {
	pos := p.pos
	if p.state == "playing" {
		pos += time.Since(p.posAt).Seconds()
	}
	if p.cur != nil && p.cur.plan.Duration > 0 {
		pos = min(pos, p.cur.plan.Duration)
	}
	return pos
}

func (p *screenPlay) setLocked(state string, pos float64) {
	p.state, p.pos, p.posAt = state, pos, time.Now()
}

func (p *screenPlay) view() screenPlayView {
	unavailable := p.unavailable()
	p.mu.Lock()
	defer p.mu.Unlock()
	v := screenPlayView{Screen: p.dev, ItemID: p.req.ItemID, State: p.state, Error: p.err, Position: p.positionLocked(), Tracks: nonNil(p.tracks), Track: p.req.Subtitle, Unavailable: unavailable}
	if p.cur != nil {
		v.Title, v.Subtitle, v.Duration = p.cur.title, p.cur.subtitle, p.cur.plan.Duration
	}
	v.screenExtras = p.extrasLocked()
	return v
}

func (p *screenPlay) control(action string, value float64) error {
	conn := p.connection()
	p.mu.Lock()
	p.alone = 0
	cur, pos, asking := p.cur, p.positionLocked(), p.state == stateAsking
	p.mu.Unlock()
	if cur == nil || p.over() {
		return errStarting
	}
	if asking && action != "next" {
		return errAsking
	}
	var err error
	switch action {
	case "pause":
		if err = conn.Pause(); err == nil {
			p.mu.Lock()
			p.setLocked("paused", pos)
			p.mu.Unlock()
		}
	case "resume":
		if err = conn.Resume(); err == nil {
			p.mu.Lock()
			p.setLocked("playing", pos)
			p.mu.Unlock()
		}
	case "seek":
		p.touch()
		value = max(0, value)
		if d := cur.plan.Duration; d > 0 {
			value = min(value, max(0, d-1))
		}
		if err = conn.Seek(value); err == nil {
			p.mu.Lock()
			p.setLocked(p.state, value)
			p.mu.Unlock()
		}
	case "subtitle":
		p.touch()
		err = p.setSubtitle(conn, cur, int(value))
	case "audio":
		p.touch()
		err = p.setAudio(cur, int(value))
	case "next":
		err = p.playNext()
	case "volume":
		err = conn.SetVolume(value, false)
	case "mute":
		err = setMuted(conn, value != 0)
	}
	p.wake()
	return err
}

// setSubtitle switches the track on the TV. Pictures that it can't show itself
// are part of the video, so turning those on or off takes another stream.
func (p *screenPlay) setSubtitle(conn screens.Conn, cur *openedPlan, idx int) error {
	p.mu.Lock()
	tracks := p.tracks
	p.mu.Unlock()
	i := slices.IndexFunc(tracks, func(t store.Stream) bool { return t.Index == idx })
	if idx >= 0 && i < 0 {
		return errors.New("those subtitles are no longer there")
	}
	image := i >= 0 && !tracks[i].TextSub
	convert := i >= 0 && p.converts(tracks[i], cur, conn.Formats())
	possible := p.s.St.Config().EnableTranscode
	if convert && !possible {
		return errImageSubs
	}
	burn := cur.plan.BurnSubs || convert
	apart := false
	if !burn {
		err := conn.SetTrack(max(idx, -1) + 1)
		if err != nil && (!image || !errors.Is(err, screens.ErrTracks)) {
			return err
		}
		apart = err != nil
		if apart && !possible {
			return errImageSubs
		}
		burn = apart
	}
	p.mu.Lock()
	p.subsApart = p.subsApart || apart
	p.req.Subtitle = max(idx, -1)
	p.reload = burn
	p.mu.Unlock()
	return nil
}

// run plays the title, then the next ones.
func (p *screenPlay) run() {
	defer close(p.done)
	for {
		st := p.playTitle()
		if st.State == screens.Ended && !st.Stay && !p.quitting() {
			ok, failed := p.stillThere()
			if ok && p.next() {
				continue
			}
			if failed != nil {
				st = *failed
			}
		}
		p.mu.Lock()
		conn := p.conn
		// Something else has the screen once this was closed on the TV.
		stop := st.State != screens.Closed
		if p.quitting() {
			stop = p.give
		}
		failed := st.State == screens.Failed && !p.quitting()
		if failed {
			p.state, p.err = "failed", st.Reason
		}
		p.mu.Unlock()
		if stop {
			conn.Stop()
		}
		conn.Close()
		if failed {
			p.s.Log.Warnf("tv: %s: %s", p.dev.Name, st.Reason)
			time.AfterFunc(screenErrorKeep, func() { p.s.dropScreen(p) })
		} else {
			p.s.dropScreen(p)
		}
		return
	}
}

// next moves on to the following title, if that is wanted.
func (p *screenPlay) next() bool {
	p.mu.Lock()
	req, cur := p.req, p.cur
	p.alone++
	ok := (req.Autoplay || p.advance) && p.alone <= unattendedMax && cur != nil
	var sub *store.Stream
	for i := range p.tracks {
		if p.tracks[i].Index == req.Subtitle {
			sub = &p.tracks[i]
		}
	}
	p.advance = false
	p.mu.Unlock()
	if !ok {
		return false
	}
	it, queue := p.follows(req, cur)
	if it == nil {
		return false
	}
	files, err := p.s.St.ItemFiles(it.ID)
	if err != nil || len(files) == 0 {
		return false
	}
	req.ItemID, req.FileID, req.Start, req.Subtitle, req.Audio, req.Queue = it.ID, files[0].ID, 0, -1, nil, queue
	if it.UserData != nil { // finishing one clears its position
		req.Start = it.UserData.Position
	}
	if sub != nil && files[0].Info != nil {
		// The same kind of subtitles as for this one.
		for _, x := range p.s.subtitleStreams(files[0]) {
			if x.Language == sub.Language && x.Forced == sub.Forced && (req.Subtitle < 0 || x.TextSub == sub.TextSub) {
				req.Subtitle = x.Index
				if x.TextSub == sub.TextSub {
					break
				}
			}
		}
	}
	p.mu.Lock()
	p.req = req
	// The language chosen for this one picks the track (chooseAudio).
	p.audio, p.inside = -1, -1
	p.skipped = screenSkipped{}
	p.setLocked("starting", req.Start)
	p.mu.Unlock()
	return true
}

// screenTry is how a title is sent to a TV. Each failure takes something
// away, in the order that keeps the most quality and work off the server.
type screenTry struct {
	stereo bool // no surround sound the TV has to decode
	h264   bool // a baseline device: H.264 to 1080p
	server bool // convert everything (after a failure that explains nothing)
}

// after returns what to try once plan failed, and whether anything is left.
func (t screenTry) after(plan *stream.Plan, video string) (screenTry, bool) {
	switch {
	case plan.Surround && !t.stereo:
		t.stereo = true
	case plan.VideoCopy && video != "h264" && !t.h264:
		t.h264 = true
	case plan.Method != "transcode" && !t.server:
		t.server = true
	default:
		return t, false
	}
	return t, true
}

// playTitle plays p.req until it ends, trying other formats if the TV fails.
func (p *screenPlay) playTitle() screens.Status {
	s := p.s
	limits := s.St.ScreenLimits(p.dev.ID)
	first := screenTry{stereo: limits.Stereo > 0, h264: limits.H264 > 0}
	// Players on the TV itself (FCast) get the original file where they can.
	f, formats, kind := p.file(), p.connection().Formats(), ""
	refused := false // the original
	if f != nil {
		kind = screenVideoKind(f)
		refused = limits.Refuses[kind] > 0
	}
	learn := func(ok bool) {
		if kind != "" && p.dev.Kind == screens.FCast && limits.CanPlay(kind, ok) {
			s.St.SetScreenLimits(p.dev.ID, limits)
		}
	}
	format := false // the TV said that it can't play this kind of video
	p.chooseAudio(f, formats)
	try := first
	retried := false
	for {
		if p.quitting() {
			return screens.Status{State: screens.Closed}
		}
		whole := !refused && p.takesWhole(f, formats)
		direct := whole && !p.burns(f, p.connection())
		if !direct && p.dropImageSubs(f) {
			direct = whole
		}
		var prof *stream.CastProfile
		if p.dev.Kind == screens.FCast {
			without := ""
			if format {
				without = kind
			}
			prof = screenProfile(formats, limits, without)
		}
		cur, err := p.open(try, direct, prof)
		if err != nil {
			return screens.Status{State: screens.Failed, Reason: err.Error()}
		}
		proven := false
		st := p.playPlan(cur, func() {
			// It plays: what was taken away is what the TV can't do.
			proven = true
			if direct || format {
				learn(direct)
			}
			if direct || p.dev.Kind != screens.Cast || try == first {
				return
			}
			now := time.Now().Unix()
			if try.stereo && !first.stereo {
				limits.Stereo = now
			}
			if try.h264 && !first.h264 {
				limits.H264 = now
			}
			s.St.SetScreenLimits(p.dev.ID, limits)
		})
		p.mu.Lock()
		again := p.reload
		p.reload = false
		p.req.Start = p.positionLocked()
		if again {
			p.setLocked("starting", p.req.Start)
		}
		p.mu.Unlock()
		s.Sess.Stop(cur.plan.SessionID, p.user)
		if again && !st.State.Final() {
			continue
		}
		if st.State != screens.Failed || p.quitting() || p.stopped {
			return st
		}
		s.Log.Infof("tv: %s couldn't play %s (%s, %s): %s", p.dev.Name, cur.title, cur.plan.VideoOut, cur.plan.AudioOut, st.Reason)
		if proven && !retried {
			// It could play this, so something else went wrong: once more.
			retried = true
		} else if direct && st.Format {
			refused, format = true, true
		} else if direct {
			// That is all there is to go by: send what every player takes.
			refused, try = true, screenTry{stereo: true, h264: true, server: true}
		} else {
			video := ""
			if v := cur.file.Info.Video(); v != nil {
				video = v.Codec
			}
			var more bool
			if try, more = try.after(cur.plan, video); !more {
				return screens.Status{State: screens.Failed, Reason: p.dev.Name + " couldn't play this: " + st.Reason}
			}
		}
		p.mu.Lock()
		p.setLocked("starting", p.req.Start)
		p.mu.Unlock()
	}
}

// open plans p.req for the TV and opens the play session.
func (p *screenPlay) open(try screenTry, direct bool, prof *stream.CastProfile) (*openedPlan, error) {
	s := p.s
	// Checked each time: the account may have been signed out or lost
	// access since.
	u, err := s.St.TokenUser(p.token)
	if err != nil || u == nil || u.ID != p.user {
		return nil, errors.New("the account that started this was signed out")
	}
	if !s.mayPlayOnTV(u) {
		return nil, errors.New("playing on a TV was turned off")
	}
	p.mu.Lock()
	r, audio := p.req, p.audio
	if audio < 0 && !direct {
		audio = p.inside
	}
	p.mu.Unlock()
	req := planReq{ItemID: r.ItemID}
	req.FileID, req.Start, req.Audio, req.Subtitle = r.FileID, r.Start, audio, r.Subtitle
	req.AudioLang, req.VoiceBoost, req.Mode = r.AudioLang, r.VoiceBoost, "auto"
	if direct {
		// Subtitles are sent beside the file, if the player takes any.
		req.Mode, req.Subtitle, req.Caps = "direct", -1, stream.Caps{}
	} else {
		req.Cast = &castReq{Profile: "uhd", Stereo: try.stereo, profile: prof}
		if try.h264 {
			req.Cast.Profile, req.Cast.profile = "chromecast", nil
		}
		if try.server {
			req.Mode = "transcode"
		}
	}
	host, _, _ := net.SplitHostPort(p.dev.Addr)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cur, err := s.openPlan(ctx, u, req, viewer{ip: host, token: p.token, client: "TV (" + p.dev.Name + ")", screen: true})
	if err != nil {
		return nil, err
	}
	if cur.wait {
		return nil, errors.New("all of the server's transcodes are in use. Try again in a while")
	}
	if hides(r, cur.item) {
		cur.subtitle, _, _ = strings.Cut(cur.subtitle, " · ")
	}
	next, _ := p.follows(r, cur)
	subs := p.connection().Subtitles()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cur, p.following = cur, next
	p.tracks = nil
	if subs {
		p.tracks = s.subtitleStreams(cur.file)
	}
	p.setLocked("starting", r.Start)
	return cur, nil
}

// media describes an opened plan to the TV, with the address of this server
// that it reaches.
func (p *screenPlay) media(cur *openedPlan, conn screens.Conn) screens.Media {
	ip, formats := conn.LocalIP(), conn.Formats()
	_, port, err := net.SplitHostPort(p.s.ListenAddr)
	if err != nil {
		port = "8420"
	}
	base := "http://" + net.JoinHostPort(ip.String(), port)
	next := p.nextMedia(cur, base, formats)
	plan := cur.plan
	inside := map[int]int{} // tracks the TV can show from the file, by index
	n := 0
	for _, t := range cur.file.Info.Streams {
		if t.Type == "subtitle" {
			if n++; plan.Method == "direct" && p.showsInside(t, formats) {
				inside[t.Index] = n
			}
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	m := screens.Media{URL: base + plan.URL, Mime: "application/x-mpegurl", Title: cur.title, Subtitle: cur.subtitle,
		Duration: plan.Duration, Start: p.req.Start, Next: next, Autoplay: p.req.Autoplay && p.alone < unattendedMax,
		Art: p.address(base, "art", cur.item.ID), Chapters: screenChapters(cur, hides(p.req, cur.item))}
	if plan.HLS {
		m.Segments = cmp.Or(plan.Segments, "ts")
	} else {
		m.Mime = videoMime(cur.file.Path)
		m.Audio, m.Subs = fileTracks(cur.file)
	}
	if plan.BurnSubs {
		return m
	}
	key := "?sid=" + plan.SessionID + "&k=" + p.s.Sess.StreamKey(plan.SessionID)
	for _, t := range p.tracks {
		if !t.TextSub && inside[t.Index] == 0 {
			continue
		}
		x := screens.Track{ID: t.Index + 1, InFile: inside[t.Index], Name: cmp.Or(t.Title, t.Language, "Subtitles"), Language: cmp.Or(t.Language, "und")}
		if t.TextSub {
			ext := ".vtt"
			if stream.IsASS(t.Codec) && !t.Downloaded && formats.ShowsSubtitle(t.Codec) {
				ext = ".ass" // keeps its looks
			}
			x.URL = base + "/api/files/" + strconv.FormatInt(cur.file.ID, 10) + "/subs/" + strconv.Itoa(t.Index) + ext + key
		}
		m.Tracks = append(m.Tracks, x)
		if t.Index == p.req.Subtitle {
			m.Track = t.Index + 1
		}
	}
	return m
}

func videoMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	case ".avi":
		return "video/x-msvideo"
	case ".ts", ".m2ts", ".mts":
		return "video/mp2t"
	}
	return "video/mp4"
}

// playPlan loads an opened plan on the TV and follows it to its end, saving
// progress. proven is called once it has played for a few seconds.
func (p *screenPlay) playPlan(cur *openedPlan, proven func()) screens.Status {
	conn := p.connection()
	start, media := p.req.Start, p.media(cur, conn)
	// What came in until now is about the title before: a TV that went on by
	// itself just now mustn't take this one along.
	p.mu.Lock()
	p.reports = nil
	p.mu.Unlock()
	if err := conn.Load(media); err != nil {
		if p.quitting() {
			return screens.Status{State: screens.Closed}
		}
		if errors.Is(err, screens.ErrNotAllowed) {
			p.stopped = true // another format won't change the answer
			err = errors.New(p.dev.Name + " didn't allow it")
		}
		if errors.Is(err, screens.ErrClosed) {
			p.stopped = true // nobody is left to try another format with
		}
		return screens.Status{State: screens.Failed, Position: start, Reason: err.Error(), Format: errors.Is(err, screens.ErrFormat)}
	}
	p.mu.Lock()
	if p.state == "starting" {
		p.setLocked("buffering", start)
	}
	p.mu.Unlock()
	p.loaded(conn, cur)
	p.labelAudio(cur)
	beat := time.NewTicker(screenBeat)
	defer beat.Stop()
	skip := time.NewTicker(screenSkipCheck)
	defer skip.Stop()
	played, was := false, ""
	var stalls screenStalls
	for {
		var end *screens.Status
		save := false
		select {
		case <-p.quit:
			end = &screens.Status{State: screens.Closed}
		case <-beat.C:
			save = true
		case <-skip.C:
			p.autoSkip(conn, cur)
		case <-p.signal:
		}
		p.mu.Lock()
		reports, ok := p.reports, false
		p.reports = nil
		for i, st := range reports {
			if st.State.Final() {
				if end == nil {
					end = &reports[i]
				}
				break
			}
			if !played && st.State == screens.Playing && st.Position > start+screenProof {
				played = true
				ok = true
			}
			if st.State == screens.Paused && p.state == string(screens.Playing) {
				p.alone = 0 // someone used the TV's own remote
			}
			stalls.see(st.State, p.askedLocked(st), time.Now())
			p.setLocked(string(st.State), st.Position)
		}
		p.mu.Unlock()
		if end == nil {
			p.followTracks(conn, cur)
			p.labelAudio(cur)
		}
		p.mu.Lock()
		pos, paused, reload := p.positionLocked(), p.state == "paused", p.reload
		buffering, advance := p.state == "buffering", p.advance
		save = save || end != nil || advance || p.state != was
		was = p.state
		p.mu.Unlock()
		if ok {
			proven()
		}
		if end != nil && end.State == screens.Advanced {
			pos = p.advancedAt(end.Position, cur.plan.Duration)
		}
		if end != nil && end.State == screens.Ended && cur.plan.Duration > 0 {
			pos = cur.plan.Duration
		}
		if save {
			_, err := p.s.Sess.Heartbeat(cur.plan.SessionID, p.user, pos, paused, stalls.stats(buffering, time.Now()))
			if errors.Is(err, stream.ErrStopped) && end == nil {
				p.stopped = true
				return screens.Status{State: screens.Failed, Position: pos, Reason: err.Error()}
			}
		}
		switch {
		case end == nil && advance:
			return screens.Status{State: screens.Ended, Position: pos}
		case end == nil && reload:
			return screens.Status{State: screens.Paused, Position: pos}
		case end == nil:
		case end.State == screens.Advanced:
			return screens.Status{State: screens.Ended, Position: pos}
		case end.State == screens.Lost && p.rejoin():
			conn = p.connection()
		case end.State == screens.Lost:
			return screens.Status{State: screens.Closed, Position: pos}
		default:
			return *end
		}
	}
}

// rejoin connects again to a TV whose connection dropped, and reports
// whether it is still playing this.
func (p *screenPlay) rejoin() bool {
	old := p.connection()
	for _, wait := range []time.Duration{0, 2 * time.Second, 5 * time.Second, 10 * time.Second} {
		select {
		case <-p.quit:
			return false
		case <-time.After(wait):
		}
		c, err := screens.Dial(p.dev, p.push)
		if err != nil {
			continue
		}
		if err := c.Rejoin(old); err != nil {
			c.Close()
			return false
		}
		p.mu.Lock()
		p.conn = c
		p.mu.Unlock()
		return true
	}
	return false
}
