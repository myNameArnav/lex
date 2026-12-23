package screens

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// FCast v3, for players that don't announce v4 (fcast4.go): a uint32 length (little endian, counting the opcode), an opcode
// and a JSON body, over plain TCP.

const (
	fcPlay           = 1
	fcPause          = 2
	fcResume         = 3
	fcStop           = 4
	fcSeek           = 5
	fcPlaybackUpdate = 6
	fcPlaybackError  = 9
	fcVersion        = 11
	fcPing           = 12
	fcPong           = 13
	fcInitial        = 14

	fcMax = 32000 // largest packet the protocol allows
	// fcStart is how long a player may take to start before it counts as
	// failed: it doesn't answer Play itself.
	fcStart = 45 * time.Second
	// fcEndSlack: a player that goes idle this close to the end finished;
	// further from it, someone closed it.
	fcEndSlack = 15
)

type fcastConn struct {
	c    net.Conn
	on   func(Status)
	dead chan struct{}
	wmu  sync.Mutex

	mu      sync.Mutex
	loaded  bool // Load ran and the media hasn't ended
	started bool // the player reported it playing
	idle    bool // the player's last report
	dur     float64
	pos     float64
	failed  chan string // the loading media's fate: "" once it started
	busy    string
	hello   chan struct{} // closed at the receiver's Initial message
	greeted bool
	closing bool
	vol     Volume
}

func dialFCast(addr string, on func(Status)) (*fcastConn, error) {
	c, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, err
	}
	k := &fcastConn{c: c, on: on, dead: make(chan struct{}), hello: make(chan struct{})}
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
	err = k.send(fcVersion, msg{"version": 3})
	if err == nil {
		err = k.send(fcInitial, msg{"displayName": "Lex", "appName": "Lex"})
	}
	if err != nil {
		k.Close()
		return nil, err
	}
	return k, nil
}

func (k *fcastConn) LocalIP() net.IP { return localIP(k.c) }

func (k *fcastConn) Close() {
	k.mu.Lock()
	k.closing = true
	k.mu.Unlock()
	k.c.Close()
}

// Busy: a v3 receiver says what it plays in its first message.
func (k *fcastConn) Busy() string {
	select {
	case <-k.hello:
	case <-k.dead:
	case <-time.After(2 * time.Second):
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.busy
}

func (k *fcastConn) Load(m Media) error {
	k.mu.Lock()
	playing := k.started
	k.loaded, k.started = false, false
	k.mu.Unlock()
	if playing {
		// Reports about the last video could pass for this one's: let the
		// player go idle first.
		k.send(fcStop, nil)
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && !k.isIdle(); {
			time.Sleep(50 * time.Millisecond)
		}
	}
	res := make(chan string, 1)
	k.mu.Lock()
	k.idle = false
	k.loaded, k.started, k.failed = true, false, res
	k.dur, k.pos = m.Duration, m.Start
	k.mu.Unlock()
	title := m.Title
	if m.Subtitle != "" {
		title += " · " + m.Subtitle
	}
	err := k.send(fcPlay, msg{"container": m.Mime, "url": m.URL, "time": m.Start, "metadata": msg{"type": 0, "title": title}})
	why := ""
	if err == nil {
		t := time.NewTimer(fcStart)
		defer t.Stop()
		select {
		case why = <-res:
		case <-k.dead:
			err = ErrClosed
		case <-t.C:
			why = "it didn't start in time"
		}
	}
	k.mu.Lock()
	k.failed = nil
	if err != nil || why != "" {
		k.loaded = false
	}
	k.mu.Unlock()
	if why != "" {
		return errors.New("the TV couldn't play it (" + why + ")")
	}
	return err
}

func (k *fcastConn) Pause() error                    { return k.command(fcPause, nil) }
func (k *fcastConn) Resume() error                   { return k.command(fcResume, nil) }
func (k *fcastConn) Seek(t float64) error            { return k.command(fcSeek, msg{"time": t}) }
func (k *fcastConn) SetTrack(id int) error           { return ErrTracks }
func (k *fcastConn) Subtitles() bool                 { return false }
func (k *fcastConn) SetAudio(int) error              { return ErrTracks }
func (k *fcastConn) Selected() (audio, subtitle int) { return -1, -1 }
func (k *fcastConn) Formats() Formats                { return Formats{} }

func (k *fcastConn) command(op byte, body msg) error {
	k.mu.Lock()
	ok := k.started
	k.mu.Unlock()
	if !ok {
		return errStarting
	}
	return k.send(op, body)
}

func (k *fcastConn) Stop() error {
	k.mu.Lock()
	k.loaded, k.started = false, false
	k.mu.Unlock()
	return k.send(fcStop, nil)
}

func (k *fcastConn) Rejoin(old Conn) error {
	o, ok := old.(*fcastConn)
	if !ok {
		return ErrClosed
	}
	o.mu.Lock()
	loaded, dur, pos, vol := o.loaded, o.dur, o.pos, o.vol
	o.mu.Unlock()
	if !loaded {
		return ErrClosed
	}
	k.mu.Lock()
	k.loaded, k.started, k.dur, k.pos, k.vol = true, true, dur, pos, vol
	k.mu.Unlock()
	return nil
}

func fcastEncode(op byte, body msg) []byte {
	var j []byte
	if body != nil {
		j, _ = json.Marshal(body)
	}
	return fcastPacket(op, j)
}

func fcastPacket(op byte, body []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(body)+1))
	return append(append(b, op), body...)
}

func fcastDecode(r io.Reader, most uint32) (op byte, body []byte, err error) {
	var n uint32
	if err = binary.Read(r, binary.LittleEndian, &n); err != nil {
		return
	}
	if n < 1 || n > most {
		return 0, nil, errors.New("bad packet size")
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(r, b); err != nil {
		return
	}
	return b[0], b[1:], nil
}

func (k *fcastConn) send(op byte, body msg) error {
	k.wmu.Lock()
	defer k.wmu.Unlock()
	k.c.SetWriteDeadline(time.Now().Add(castAsk))
	if _, err := k.c.Write(fcastEncode(op, body)); err != nil {
		return ErrClosed
	}
	return nil
}

func (k *fcastConn) read() {
	defer func() {
		k.c.Close()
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
		op, body, err := fcastDecode(k.c, fcMax)
		if err != nil {
			return
		}
		switch op {
		case fcPing:
			k.send(fcPong, nil)
		case fcInitial:
			var m struct {
				PlayData json.RawMessage `json:"playData"`
			}
			json.Unmarshal(body, &m)
			k.mu.Lock()
			if len(m.PlayData) > 0 && string(m.PlayData) != "null" {
				k.busy = "another video"
			}
			if !k.greeted {
				k.greeted = true
				close(k.hello)
			}
			k.mu.Unlock()
		case fcPlaybackError:
			var m struct {
				Message string `json:"message"`
			}
			json.Unmarshal(body, &m)
			k.fail(clean(m.Message))
		case fcVolumeUpdate:
			var m struct {
				Volume *float64 `json:"volume"`
			}
			if json.Unmarshal(body, &m) == nil && m.Volume != nil {
				k.keepVolume(*m.Volume)
			}
		case fcPlaybackUpdate:
			var m struct {
				State    int     `json:"state"`
				Time     float64 `json:"time"`
				Duration float64 `json:"duration"`
			}
			if json.Unmarshal(body, &m) == nil {
				k.update(m.State, m.Time, m.Duration)
			}
		}
	}
}

func (k *fcastConn) isIdle() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.idle
}

// fail reports an error: to Load while it waits, else as the end.
func (k *fcastConn) fail(why string) {
	if why == "" {
		why = "playback error"
	}
	k.mu.Lock()
	res, loaded, pos := k.failed, k.loaded, k.pos
	k.failed = nil
	k.loaded, k.started = false, false
	k.mu.Unlock()
	if res != nil {
		res <- why
	} else if loaded {
		k.on(Status{State: Failed, Position: pos, Reason: why})
	}
}

func (k *fcastConn) update(state int, t, dur float64) {
	k.mu.Lock()
	k.idle = state == 0
	if !k.loaded || (state == 0 && !k.started) {
		// Nothing of ours, or what was there before our Play.
		k.mu.Unlock()
		return
	}
	if state == 0 {
		k.loaded, k.started = false, false
		st := Status{State: Closed, Position: k.pos}
		if k.dur > 0 && k.pos >= k.dur-fcEndSlack {
			st.State = Ended
		}
		k.mu.Unlock()
		k.on(st)
		return
	}
	if !k.started && state != 1 {
		// Paused is also what a player reports while it fills its buffer.
		k.mu.Unlock()
		return
	}
	k.started = true
	k.pos = t
	if dur > 0 {
		k.dur = dur
	}
	res := k.failed
	k.failed = nil
	k.mu.Unlock()
	if res != nil {
		res <- ""
	}
	st := Status{State: Playing, Position: t}
	if state == 2 {
		st.State = Paused
	}
	k.on(st)
}
