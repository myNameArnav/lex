package screens

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"

	"lex/internal/flat"
)

// FCast v4 (https://docs.fcast.org/protocol/v4/): the packets of v3, but
// after a plain Version from each side the connection becomes TLS 1.3, with
// a key the TV announces, and the messages are FlatBuffers. Numbers below
// are those of the schema, fcast.fbs.

const (
	fcFlat = 20

	fc4Max = 512 << 10 // largest packet

	m4Load           = 1
	m4Progress       = 2
	m4Volume         = 3
	m4State          = 4
	m4Speed          = 5
	m4SenderIntro    = 6
	m4ReceiverIntro  = 7
	m4Stop           = 8
	m4Tracks         = 13
	m4ChangeTrack    = 14
	m4QueueSelected  = 15
	m4AddSubtitle    = 16
	m4ProgressPeriod = 17
	m4Error          = 23

	s4Idle      = 0
	s4Buffering = 1
	s4Playing   = 2
	s4Paused    = 3
	s4Ended     = 4

	trackAudio        = 1 // MediaTrackType
	trackSubtitle     = 2
	trackMetaAudio    = 2 // MediaTrackMetadata
	trackMetaSubtitle = 3

	source4Item  = 1 // MediaSource
	source4Queue = 2
	position4    = 1 // QueuePosition: by index
	meta4Video   = 1 // Metadata

	fc4Intro = 1 // number of the packet with the introduction

	err4Format = 5 // ErrorKind
	err4State  = 7

	// fc4Silent is after how long without a word about a Load the TV is
	// taken to be asking whether to allow it: there is no message for that.
	fc4Silent = 3 * time.Second
	// fc4Allow is how long someone has to answer it.
	fc4Allow = 2 * time.Minute
	// fc4Stale is how long a TV that was playing already may take to say
	// that it stopped that for a Load. Until then "playing" may be about
	// what was there before.
	fc4Stale = 1500 * time.Millisecond
	// fc4Why is how long after going idle a TV may say that it failed.
	fc4Why = 500 * time.Millisecond
)

var err4Kinds = []string{"it didn't understand the request", "it couldn't get the file", "seek out of range", "volume out of range",
	"speed out of range", "it doesn't support the format", "it didn't understand the request", "it can't do that now",
	"no such queue position", "it is playing that", "its queue is full", "it didn't understand the request", "an error in the player"}

// loadResult is why a Load failed; the zero value is that it plays.
type loadResult struct {
	why    string
	format bool
	// asking: it didn't take the request itself, whatever is in it.
	asking bool
}

func (r loadResult) Error() string { return "the TV couldn't play it (" + r.why + ")" }

func (r loadResult) Is(err error) bool { return r.format && err == ErrFormat }

type fcast4Conn struct {
	raw  net.Conn // LocalIP
	c    *tls.Conn
	on   func(Status)
	dead chan struct{}

	wmu  sync.Mutex
	sent uint32 // packets sent, which is how an Error names one

	mu       sync.Mutex
	loaded   bool // Load ran and the media hasn't ended
	started  bool // the TV reported it playing
	state    uint8
	url      string
	dur, pos float64
	stale    bool   // it was playing when Load ran and hasn't stopped that yet
	resuming bool   // it may say 0 before it gets to where the Load starts
	load     uint32 // number of the Load packet
	failed   chan loadResult
	signs    chan struct{} // the TV is working on the Load
	tracks4                // which tracks there are and which play (fcast4_tracks.go)
	formats  Formats
	name     string
	app      string // the player, and its version
	version  string
	barred   bool // it doesn't want to hear from this server
	vol      Volume
	// How loud and fast it played. A player may go back to its defaults
	// between two videos.
	loud, speed float32
	heard       bool        // loud is known
	queued      bool        // the Load has the next title too
	single      bool        // it doesn't take queues
	subs        bool        // it takes subtitles
	ending      *time.Timer // reports the end after Idle
	busy        bool
	hello       chan struct{} // closed at the introduction
	greeted     bool
	known       chan struct{} // closed once it said what it is doing
	told        bool
	closing     bool
}

// parseKey reads the fingerprint of a TV's key, or returns nil.
func parseKey(s string) []byte {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == sha256.Size {
		return b
	}
	return nil
}

// dialFCast4 connects to a TV that announced key. One that then doesn't
// speak v4, or has another key, isn't that TV: there is no going back to an
// unencrypted version.
func dialFCast4(addr, key string, on func(Status)) (*fcast4Conn, error) {
	fp := parseKey(key)
	if fp == nil {
		return nil, ErrKey
	}
	return connect4(addr, fp, on)
}

// connect4 connects to a TV with this key, or with any if it is nil.
func connect4(addr string, key []byte, on func(Status)) (*fcast4Conn, error) {
	raw, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, err
	}
	raw.SetDeadline(time.Now().Add(dialTimeout))
	c, err := upgrade(raw, key)
	if err != nil {
		raw.Close()
		return nil, err
	}
	raw.SetDeadline(time.Time{})
	k := &fcast4Conn{raw: raw, c: c, on: on, sent: 1, dead: make(chan struct{}), hello: make(chan struct{}), known: make(chan struct{})}
	go k.read()
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-k.dead:
				return
			case <-t.C:
				k.send(fcPing, nil)
			}
		}
	}()
	// The names are how a TV recognises a sender it allowed: keep them.
	_, err = k.message(m4SenderIntro, flat.Table{flat.Table{"Lex", "Lex"}})
	if err == nil {
		_, err = k.message(m4ProgressPeriod, flat.Table{uint64(time.Second / time.Microsecond)})
	}
	if err != nil {
		// A TV that turns Lex away may hang up before all of this is sent.
		// Then Load says so, which is more than that the connection failed.
		k.wait(nil, time.Second) // for read to get to the end
		k.mu.Lock()
		barred := k.barred
		k.mu.Unlock()
		if !barred {
			k.Close()
			return nil, err
		}
	}
	return k, nil
}

func upgrade(raw net.Conn, key []byte) (*tls.Conn, error) {
	if _, err := raw.Write(fcastEncode(fcVersion, msg{"version": 4})); err != nil {
		return nil, err
	}
	// Read to the byte: what follows may be TLS already.
	op, body, err := fcastDecode(raw, fcMax)
	if err != nil {
		return nil, err
	}
	var v struct{ Version int }
	if json.Unmarshal(body, &v); op != fcVersion || v.Version < 4 {
		return nil, errors.New("the TV announced FCast v4 but doesn't speak it")
	}
	c := tls.Client(raw, &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The certificate is self-signed and names nobody. Its key is what
		// counts, and TLS has the TV prove that it holds it.
		InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			got := sha256.Sum256(s.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if key != nil && subtle.ConstantTimeCompare(got[:], key) != 1 {
				return ErrKey
			}
			return nil
		},
	})
	return c, c.Handshake()
}

func (k *fcast4Conn) LocalIP() net.IP { return localIP(k.raw) }

func (k *fcast4Conn) Close() {
	k.mu.Lock()
	k.closing = true
	k.mu.Unlock()
	k.raw.Close()
}

// Busy: a TV that plays something says so right after its introduction.
func (k *fcast4Conn) Busy() string {
	k.wait(k.hello, 2*time.Second)
	k.wait(k.known, 300*time.Millisecond)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.busy {
		return "another video"
	}
	return ""
}

func (k *fcast4Conn) wait(ch chan struct{}, d time.Duration) {
	select {
	case <-ch:
	case <-k.dead:
	case <-time.After(d):
	}
}

func (k *fcast4Conn) Subtitles() bool {
	k.wait(k.hello, 2*time.Second)
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.subs
}

func (k *fcast4Conn) Load(m Media) error {
	// Its greeting may tell of what it played before.
	k.Busy()
	k.mu.Lock()
	queue := m.Next != nil && !k.single
	k.mu.Unlock()
	err := k.load4(m, queue)
	if r := (loadResult{}); queue && errors.As(err, &r) && r.asking {
		k.mu.Lock()
		k.single = true
		k.mu.Unlock()
		err = k.load4(m, false)
	}
	if err != nil {
		return err
	}
	// Also for none: the player may show a track of the file by itself.
	// The video plays on without the subtitles if this fails.
	k.SetTrack(m.Track)
	return nil
}

// itemLocked is m as a MediaItem.
func (k *fcast4Conn) itemLocked(m Media) flat.Table {
	title := m.Title
	if m.Subtitle != "" {
		title += " · " + m.Subtitle
	}
	mime := m.Mime
	if m.Segments != "" {
		mime = "application/vnd.apple.mpegurl"
	}
	t := flat.Table{mime, m.URL, micros(m.Start), nil, nil, nil, title, nil, nil, nil}
	if k.heard {
		t[3] = k.loud
	}
	if k.speed > 0 {
		t[4] = k.speed
	}
	if m.Art != "" {
		t[7] = m.Art
	}
	if len(m.Chapters) > 0 {
		l := make([]flat.Table, len(m.Chapters))
		for i, c := range m.Chapters {
			l[i] = flat.Table{micros(c.Start), micros(c.End - c.Start), c.Title, nil}
			if c.Skip != "" {
				l[i][3] = c.Skip
			}
		}
		t[8], t[9] = uint8(meta4Video), flat.Table{l}
	}
	return t
}

// load4 sends m, with the title after it if queue, and waits for it to play.
func (k *fcast4Conn) load4(m Media, queue bool) error {
	res, signs := make(chan loadResult, 1), make(chan struct{}, 1)
	k.mu.Lock()
	k.loaded, k.started, k.failed, k.signs = true, false, res, signs
	k.stale = k.state == s4Playing || k.state == s4Buffering
	k.url, k.dur, k.pos, k.state, k.resuming = m.URL, m.Duration, m.Start, s4Idle, m.Start > 0
	k.tracks4 = tracks4{media: m, added: map[int]string{}, sentAs: map[uint32]int{}}
	k.queued = queue
	barred := k.barred
	load := flat.Table{uint8(source4Item), k.itemLocked(m)}
	if queue {
		next := flat.Table{m.Next.Mime, m.Next.URL, nil, nil, nil, nil, m.Next.Title, nil}
		if m.Next.Art != "" {
			next[7] = m.Next.Art
		}
		load = flat.Table{uint8(source4Queue), flat.Table{[]flat.Table{{load[1]}, {next}}, uint8(0), m.Autoplay}}
	}
	k.mu.Unlock()
	if barred {
		return ErrNotAllowed
	}
	_, err := k.message(m4Load, load)
	if err == nil {
		err = k.starting(res, signs, m.Start)
	}
	k.mu.Lock()
	k.failed, k.signs = nil, nil
	if err != nil {
		k.loaded = false
		if k.barred {
			err = ErrNotAllowed
		}
	}
	k.mu.Unlock()
	return err
}

// starting waits for a Load to play, fail or be turned down.
func (k *fcast4Conn) starting(res chan loadResult, signs chan struct{}, at float64) error {
	quiet := time.NewTimer(fc4Silent)
	defer quiet.Stop()
	limit := time.NewTimer(fc4Allow)
	defer limit.Stop()
	silent := true
	for {
		select {
		case why := <-res:
			if why == (loadResult{}) {
				return nil
			}
			if silent {
				// Turned down, if it also hangs up.
				k.wait(nil, time.Second) // only for the hang-up
				select {
				case <-k.dead:
					return ErrNotAllowed
				default:
				}
			}
			return why
		case <-k.dead:
			return ErrClosed
		case <-signs:
			if silent {
				silent = false
				limit.Reset(fcStart)
			}
		case <-quiet.C:
			if silent {
				k.on(Status{State: Waiting, Position: at})
			}
		case <-limit.C:
			if silent {
				k.message(m4Stop, flat.Table{})
				return ErrNotAllowed
			}
			return errors.New("the TV couldn't play it (it didn't start in time)")
		}
	}
}

func (k *fcast4Conn) Pause() error  { return k.setState(s4Paused) }
func (k *fcast4Conn) Resume() error { return k.setState(s4Playing) }

func (k *fcast4Conn) setState(s uint8) error {
	return k.command(m4State, flat.Table{s})
}

func (k *fcast4Conn) Seek(t float64) error {
	return k.command(m4Progress, flat.Table{micros(t)})
}

func (k *fcast4Conn) command(typ uint8, body flat.Table) error {
	k.mu.Lock()
	ok := k.started
	k.mu.Unlock()
	if !ok {
		return errStarting
	}
	_, err := k.message(typ, body)
	return err
}

func (k *fcast4Conn) Stop() error {
	k.mu.Lock()
	// The TV may not confirm it.
	k.loaded, k.started, k.busy = false, false, false
	k.mu.Unlock()
	_, err := k.message(m4Stop, flat.Table{})
	return err
}

func (k *fcast4Conn) Rejoin(old Conn) error {
	o, ok := old.(*fcast4Conn)
	if !ok {
		return ErrClosed
	}
	// What it is doing now comes with its greeting. Nothing, if it was
	// restarted.
	busy := k.Busy() != ""
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.loaded || !busy {
		return ErrClosed
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if o.queued && k.url == o.media.Next.URL {
		// It went on meanwhile.
		k.loud, k.speed, k.heard = o.loud, o.speed, o.heard
		at := o.pos
		go k.advanced(Status{State: Advanced, Position: at})
		return nil
	}
	if k.url != "" && k.url != o.url {
		return ErrClosed // someone else's
	}
	k.loaded, k.started, k.url, k.dur = true, true, o.url, o.dur
	k.load = ^uint32(0)
	k.queued, k.single = o.queued, o.single
	k.loud, k.speed, k.heard = o.loud, o.speed, o.heard
	if own := k.tracks4; own.listed {
		k.tracks4 = o.tracks4
		k.listed, k.list, k.sel = true, own.list, own.sel
	} else {
		k.tracks4 = o.tracks4
	}
	if !k.vol.Known {
		k.vol = o.vol
	}
	if k.pos == 0 {
		k.pos = o.pos
	}
	return nil
}

func micros(seconds float64) uint64 { return uint64(max(0, seconds) * 1e6) }

// message sends a FlatBuffers message and returns the packet's number.
func (k *fcast4Conn) message(typ uint8, body flat.Table) (uint32, error) {
	b := flat.Encode(flat.Table{typ, body})
	k.wmu.Lock()
	defer k.wmu.Unlock()
	n := k.sent
	if typ == m4Load {
		k.mu.Lock()
		k.load = n
		k.mu.Unlock()
	}
	return n, k.write(fcFlat, b)
}

func (k *fcast4Conn) send(op byte, body []byte) error {
	k.wmu.Lock()
	defer k.wmu.Unlock()
	return k.write(op, body)
}

func (k *fcast4Conn) write(op byte, body []byte) error {
	k.sent++
	k.c.SetWriteDeadline(time.Now().Add(castAsk))
	if _, err := k.c.Write(fcastPacket(op, body)); err != nil {
		return ErrClosed
	}
	return nil
}

func (k *fcast4Conn) read() {
	defer func() {
		k.raw.Close()
		close(k.dead)
		k.mu.Lock()
		quiet, pos := k.closing, k.pos
		k.mu.Unlock()
		if !quiet {
			k.on(Status{State: Lost, Position: pos, Reason: ErrClosed.Error()})
		}
	}()
	for {
		k.c.SetReadDeadline(time.Now().Add(silence))
		op, body, err := fcastDecode(k.c, fc4Max)
		if err != nil {
			return
		}
		switch op {
		case fcPing:
			k.send(fcPong, nil)
		case fcFlat:
			p := flat.Decode(body)
			if st, ok := k.receive(p.Uint8(0), p.Table(1)); ok && st.State == Advanced {
				k.advanced(st)
			} else if ok {
				k.on(st)
			}
		}
	}
}

// advanced reports that the TV went on to the next title. It waits there for
// the Load that plays it properly.
func (k *fcast4Conn) advanced(st Status) {
	k.message(m4State, flat.Table{uint8(s4Paused)})
	k.on(st)
}

// loadURL is what a Load is for.
func loadURL(m flat.Reader) string {
	if m.Uint8(0) != source4Queue {
		return m.Table(1).String(1)
	}
	if l, i := m.Table(1).Tables(0), int(m.Table(1).Uint8(1)); i < len(l) {
		return l[i].Table(0).String(1)
	}
	return "a queue"
}

// receive takes a message from the TV and returns what to report of it.
func (k *fcast4Conn) receive(typ uint8, m flat.Reader) (st Status, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch typ {
	case m4ReceiverIntro:
		k.introLocked(m)
	case m4Load:
		// Somebody's, or in a greeting what plays: one's own isn't sent back.
		url := loadURL(m)
		if k.started && url != k.url {
			return k.endLocked(Closed, ""), true
		}
		if !k.loaded {
			k.url = url
			k.busy = true
		}
	case m4Stop:
		if k.started {
			return k.endLocked(Closed, ""), true
		}
	case m4Progress:
		if at := m.Uint64(0); at > 0 || (m.Has(0) && !k.resuming) {
			k.pos = float64(at) / 1e6
			k.resuming = false
		}
		if d := m.Uint64(1); d > 0 {
			k.dur = float64(d) / 1e6
		}
		return k.statusLocked()
	case m4Volume:
		k.vol = k.vol.heard(float64(m.Float32(0)))
		if k.started {
			k.loud, k.heard = m.Float32(0), true
		}
	case m4Speed:
		if k.started {
			k.speed = m.Float32(0)
		}
	case m4QueueSelected:
		if k.started && k.queued && m.Uint8(0) == position4 && m.Table(1).Uint8(0) == 1 {
			return k.endLocked(Advanced, ""), true
		}
	case m4Tracks:
		k.listLocked(m)
		k.signLocked()
	case m4ChangeTrack:
		k.sel[m.Uint8(1)%3] = selected4{known: true, none: !m.Has(0), id: m.Uint32(0)}
		return k.statusLocked()
	case m4State:
		return k.stateLocked(m.Uint8(0))
	case m4Error:
		return k.errorLocked(m)
	}
	return Status{}, false
}

func (k *fcast4Conn) signLocked() {
	if k.signs != nil {
		select {
		case k.signs <- struct{}{}:
		default:
		}
	}
}

func (k *fcast4Conn) stateLocked(s uint8) (Status, bool) {
	k.state = s
	if !k.loaded {
		k.busy = s == s4Buffering || s == s4Playing || s == s4Paused
	}
	if !k.told {
		k.told = true
		close(k.known)
	}
	if !k.loaded {
		return Status{}, false
	}
	if !k.started {
		// Until it plays, the rest may be about what was there before.
		if s != s4Playing {
			if s == s4Buffering {
				k.signLocked()
			}
			k.stale = false
			return Status{State: Buffering, Position: k.pos}, s == s4Buffering
		}
		if k.stale {
			load := k.load
			time.AfterFunc(fc4Stale, func() { k.stillPlaying(load) })
			return Status{}, false
		}
		k.started = true
		if k.failed != nil {
			k.failed <- loadResult{}
			k.failed = nil
		}
	}
	switch s {
	case s4Ended:
		st := k.endLocked(Ended, "")
		st.Stay = k.queued && k.media.Autoplay
		return st, true
	case s4Idle:
		// Closed on the TV, or an error that is reported next.
		st := k.endLocked(Closed, "")
		k.ending = time.AfterFunc(fc4Why, func() { k.on(st) })
		return Status{}, false
	}
	return k.statusLocked()
}

// stillPlaying takes "playing" to be about the Load after all, from a TV that
// didn't report a stop in between.
func (k *fcast4Conn) stillPlaying(load uint32) {
	k.mu.Lock()
	var st Status
	ok := k.stale && k.loaded && !k.started && k.load == load && k.state == s4Playing
	if ok {
		k.stale = false
		st, ok = k.stateLocked(s4Playing)
	}
	k.mu.Unlock()
	if ok {
		k.on(st)
	}
}

func (k *fcast4Conn) statusLocked() (Status, bool) {
	st := Status{Position: k.pos}
	switch k.state {
	case s4Buffering:
		st.State = Buffering
	case s4Playing:
		st.State = Playing
	case s4Paused:
		st.State = Paused
	default:
		return st, false
	}
	return st, k.started
}

func (k *fcast4Conn) endLocked(s State, why string) Status {
	k.loaded, k.started = false, false
	return Status{State: s, Position: k.pos, Reason: why}
}

// errorLocked: an error is about the media when it names the Load or
// nothing at all. Others are about a command, and the media plays on.
func (k *fcast4Conn) errorLocked(m flat.Reader) (Status, bool) {
	if n := m.Uint32(1); m.Has(1) && n != k.load {
		if id, ok := k.sentAs[n]; ok {
			// It couldn't get this subtitle file. Choosing it again sends it again.
			delete(k.added, id)
		}
		if n == fc4Intro && m.Uint8(0) == err4State {
			k.barred = true
		}
		return Status{}, false
	}
	idled := k.ending != nil && k.ending.Stop()
	k.ending = nil
	if !k.loaded && !idled {
		return Status{}, false
	}
	why := "playback error"
	if i := int(m.Uint8(0)); i < len(err4Kinds) {
		why = err4Kinds[i]
	}
	format, asking := m.Uint8(0) == err4Format, false
	switch m.Uint8(0) {
	case 0, 6, 8, 10, 11: // about the packet, a queue position or a full queue
		asking = true
	}
	if k.failed != nil {
		k.failed <- loadResult{why, format, asking}
		k.failed = nil
		k.loaded = false
		return Status{}, false
	}
	st := k.endLocked(Failed, why)
	st.Format = format
	return st, true
}
