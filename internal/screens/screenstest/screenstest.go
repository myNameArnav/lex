// Package screenstest has stand-in TVs for tests: they speak the protocols
// but decode nothing, so what they "play" is up to the test.
package screenstest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"
)

type msg = map[string]any

// Load is something a TV was asked to play.
type Load struct {
	URL, Mime string
	Title     string
	Start     float64
	Tracks    []int // active subtitle track ids
	// The rest only an FCast v4 TV gets.
	Art           string
	Chapters      []string // "start-end title (skip label)", in seconds
	Volume, Speed float64
	Next          *Load // the second in the queue
	Autoplay      bool
}

// TV is a stand-in TV.
type TV struct {
	Addr string
	Key  string // the fingerprint an FCast v4 TV announces
	// Ask makes an FCast v4 TV ask about a Load; the answer comes on it.
	Ask chan bool
	// AudioTracks is how many an FCast v4 TV finds in a file, and
	// SubTracks how many subtitles besides the first (-1: not even that).
	AudioTracks, SubTracks int
	// CanVideo, CanAudio and CanSubs are the formats an FCast v4 TV says it plays.
	CanVideo, CanAudio, CanSubs []string
	// Player and Version are the app an FCast v4 TV says it is.
	Player, Version string
	// Blocks makes an FCast v4 TV turn every sender away.
	Blocks bool
	// NoQueues makes it take one title at a time.
	NoQueues bool
	// Greet is the address an FCast v4 TV tells new senders that it plays,
	// the second of a queue.
	Greet string
	// Refuse says why the TV can't play a load, or "".
	Refuse func(Load) string
	// App is what the TV shows before anything is played.
	App string
	// FixedVolume: it can't be changed over the network.
	FixedVolume bool

	mu        sync.Mutex
	level     float64
	speed     float64
	muted     bool
	conns     map[net.Conn]func(op string)
	loads     []Load
	state     string // "", playing, paused, buffering
	pos       float64
	media     int
	ours      bool // the media player is on screen
	tracks    []int
	subs      []string
	pick      func(kind uint8, id int)
	audio     int // the file's audio track an FCast v4 TV plays
	withdrawn bool
}

func start(t testing.TB, ln net.Listener, tv *TV, serve func(net.Conn)) *TV {
	tv.Addr = ln.Addr().String()
	tv.conns = map[net.Conn]func(string){}
	t.Cleanup(func() { ln.Close(); tv.Drop() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return tv
}

// Loads returns what the TV was asked to play so far.
func (tv *TV) Loads() []Load {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return append([]Load(nil), tv.loads...)
}

// Open shows another app, as with the TV's own remote.
func (tv *TV) Open(app string) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	tv.App = app
}

// Now returns the player's state ("" when nothing plays), position and
// active subtitle tracks.
func (tv *TV) Now() (state string, pos float64, tracks []int) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return tv.state, tv.pos, tv.tracks
}

// Volume returns how loud the TV is.
func (tv *TV) Volume() (level float64, muted bool) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return tv.level, tv.muted
}

// Turn changes the volume as the TV's own remote control would. A player
// (FCast) has no mute.
func (tv *TV) Turn(level float64, muted bool) {
	tv.mu.Lock()
	tv.level, tv.muted = level, muted
	tv.mu.Unlock()
	tv.tell("volume")
}

// At moves playback to pos and reports it.
func (tv *TV) At(pos float64) {
	tv.mu.Lock()
	tv.pos = pos
	tv.mu.Unlock()
	tv.tell("status")
}

// Buffer runs out of video, until Resume.
func (tv *TV) Buffer() { tv.become("buffering") }
func (tv *TV) Resume() { tv.become("playing") }

func (tv *TV) become(state string) {
	tv.mu.Lock()
	tv.state = state
	tv.mu.Unlock()
	tv.tell("status")
}

// Finish plays to the end; Fail stops with an error; Close closes the player
// as its own remote control would; Drop cuts the connections.
func (tv *TV) Finish() { tv.idle("finished") }
func (tv *TV) Fail()   { tv.idle("error") }

// Advance goes on to the next in the queue, as an FCast v4 TV does by itself
// or with its own remote; SetSpeed changes the speed there.
func (tv *TV) Advance() {
	tv.mu.Lock()
	tv.pos = 0
	tv.mu.Unlock()
	tv.tell("next")
}
func (tv *TV) SetSpeed(v float64) {
	tv.mu.Lock()
	tv.speed = v
	tv.mu.Unlock()
	tv.tell("speed")
}

func (tv *TV) Close() {
	tv.mu.Lock()
	tv.ours = false
	tv.mu.Unlock()
	tv.idle("closed")
}
func (tv *TV) Drop() {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	for c := range tv.conns {
		c.Close()
	}
}

func (tv *TV) idle(op string) {
	tv.mu.Lock()
	tv.state = ""
	tv.mu.Unlock()
	tv.tell(op)
}

func (tv *TV) tell(op string) {
	tv.mu.Lock()
	var fns []func(string)
	for _, f := range tv.conns {
		fns = append(fns, f)
	}
	tv.mu.Unlock()
	for _, f := range fns {
		f(op)
	}
}

func (tv *TV) join(c net.Conn, f func(string)) func() {
	tv.mu.Lock()
	tv.conns[c] = f
	tv.mu.Unlock()
	return func() {
		tv.mu.Lock()
		delete(tv.conns, c)
		tv.mu.Unlock()
		c.Close()
	}
}

// load records l and starts it, or returns why not.
func (tv *TV) load(l Load) string {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	tv.loads = append(tv.loads, l)
	tv.media++
	if tv.Refuse != nil {
		if why := tv.Refuse(l); why != "" {
			tv.state = ""
			return why
		}
	}
	tv.state, tv.pos, tv.tracks = "playing", l.Start, l.Tracks
	return ""
}

// NewFCast starts an FCast v3 receiver.
func NewFCast(t testing.TB) *TV {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tv := &TV{level: 0.5}
	return start(t, ln, tv, tv.fcast)
}

func (tv *TV) fcast(c net.Conn) {
	var wmu sync.Mutex
	send := func(op byte, body any) {
		var j []byte
		if body != nil {
			j, _ = json.Marshal(body)
		}
		wmu.Lock()
		defer wmu.Unlock()
		c.Write(append(append(binary.LittleEndian.AppendUint32(nil, uint32(len(j)+1)), op), j...))
	}
	var smu sync.Mutex // or an older state could be sent after a newer one
	update := func(string) {
		smu.Lock()
		defer smu.Unlock()
		state, pos, _ := tv.Now()
		send(6, msg{"state": map[string]int{"": 0, "playing": 1, "paused": 2}[state], "time": pos})
	}
	defer tv.join(c, func(op string) {
		switch op {
		case "volume":
			level, _ := tv.Volume()
			send(7, msg{"generationTime": time.Now().UnixMilli(), "volume": level})
			return
		case "error":
			send(9, msg{"message": "decoder failed"})
		}
		update(op)
	})()
	send(11, msg{"version": 3})
	for {
		var n uint32
		if binary.Read(c, binary.LittleEndian, &n) != nil || n < 1 || n > 32000 {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		var m struct {
			URL       string
			Container string
			Time      float64
			Volume    float64
			Metadata  struct{ Title string }
		}
		json.Unmarshal(b[1:], &m)
		switch b[0] {
		case 1:
			// What was there before is still reported at first.
			update("")
			if why := tv.load(Load{URL: m.URL, Mime: m.Container, Title: m.Metadata.Title, Start: m.Time}); why != "" {
				send(9, msg{"message": why})
			}
		case 2, 3, 4, 5:
			tv.mu.Lock()
			switch b[0] {
			case 2:
				tv.state = "paused"
			case 3:
				tv.state = "playing"
			case 4:
				tv.state = ""
			case 5:
				tv.pos = m.Time
			}
			tv.mu.Unlock()
		case 8:
			tv.mu.Lock()
			tv.level = m.Volume
			tv.mu.Unlock()
			continue
		case 12:
			send(13, nil)
			continue
		case 14:
			body := msg{"displayName": "Test TV"}
			if tv.App != "" {
				body["playData"] = msg{"url": "http://example.test/x"}
			}
			send(14, body)
			continue
		default:
			continue
		}
		update("")
	}
}

// certificate makes a self-signed certificate and its key's fingerprint.
func certificate(t testing.TB) (tls.Certificate, string) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	sum := sha256.Sum256(pub)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, base64.StdEncoding.EncodeToString(sum[:])
}

// NewCast starts a Google Cast receiver.
func NewCast(t testing.TB) *TV {
	cert, _ := certificate(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	tv := &TV{level: 0.5}
	return start(t, ln, tv, tv.cast)
}

const (
	nsReceiver = "urn:x-cast:com.google.cast.receiver"
	nsMedia    = "urn:x-cast:com.google.cast.media"
)

func (tv *TV) cast(c net.Conn) {
	var wmu sync.Mutex
	send := func(ns string, m msg) {
		j, _ := json.Marshal(m)
		b := []byte{8, 0}
		for _, f := range []struct {
			n byte
			s string
		}{{2, "receiver-0"}, {3, "*"}, {4, ns}, {6, string(j)}} {
			b = append(binary.AppendUvarint(append(b, f.n<<3|2), uint64(len(f.s))), f.s...)
		}
		wmu.Lock()
		defer wmu.Unlock()
		c.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...))
	}
	var smu sync.Mutex // or an older state could be sent after a newer one
	receiver := func(id any) {
		smu.Lock()
		defer smu.Unlock()
		tv.mu.Lock()
		apps := []msg{}
		if tv.ours {
			apps = append(apps, msg{"appId": "CC1AD845", "displayName": "Default Media Receiver", "sessionId": "s1", "transportId": "t1"})
		} else if tv.App != "" {
			apps = append(apps, msg{"appId": "X", "displayName": tv.App, "sessionId": "x", "transportId": "x"})
		}
		vol := msg{"level": tv.level, "muted": tv.muted, "controlType": "attenuation", "stepInterval": 0.05}
		if tv.FixedVolume {
			vol["controlType"] = "fixed"
		}
		tv.mu.Unlock()
		send(nsReceiver, msg{"type": "RECEIVER_STATUS", "requestId": id, "status": msg{"applications": apps, "volume": vol}})
	}
	media := func(id any, idle string) {
		smu.Lock()
		defer smu.Unlock()
		tv.mu.Lock()
		st := msg{"mediaSessionId": tv.media, "playerState": map[string]string{"": "IDLE", "playing": "PLAYING", "paused": "PAUSED", "buffering": "BUFFERING"}[tv.state], "currentTime": tv.pos}
		if idle != "" {
			st["idleReason"] = idle
		}
		tv.mu.Unlock()
		send(nsMedia, msg{"type": "MEDIA_STATUS", "requestId": id, "status": []msg{st}})
	}
	defer tv.join(c, func(op string) {
		switch op {
		case "status":
			media(0, "")
		case "finished":
			media(0, "FINISHED")
		case "error":
			send(nsMedia, msg{"type": "ERROR", "requestId": 0, "detailedErrorCode": 100})
			media(0, "ERROR")
		case "closed", "volume":
			receiver(0)
		}
	})()
	for {
		var n uint32
		if binary.Read(c, binary.BigEndian, &n) != nil || n > 1<<20 {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		var ns string
		var m struct {
			Type           string
			RequestID      int
			CurrentTime    *float64
			ActiveTrackIDs []int
			Volume         struct {
				Level *float64
				Muted *bool
			}
			Media struct {
				ContentURL, ContentType string
				Metadata                struct{ Title string }
			}
		}
		for len(b) > 0 {
			tag := b[0]
			v, w := binary.Uvarint(b[1:])
			b = b[1+w:]
			if tag&7 != 2 {
				continue
			}
			switch tag >> 3 {
			case 4:
				ns = string(b[:v])
			case 6:
				json.Unmarshal(b[:v], &m)
			}
			b = b[v:]
		}
		at := 0.0
		if m.CurrentTime != nil {
			at = *m.CurrentTime
		}
		if m.Type == "LOAD" {
			if why := tv.load(Load{URL: m.Media.ContentURL, Mime: m.Media.ContentType, Title: m.Media.Metadata.Title, Start: at, Tracks: m.ActiveTrackIDs}); why != "" {
				send(nsMedia, msg{"type": "LOAD_FAILED", "requestId": m.RequestID, "reason": why})
				continue
			}
		}
		tv.mu.Lock()
		switch m.Type {
		case "LAUNCH":
			tv.ours = true
		case "STOP":
			tv.ours, tv.state = false, ""
		case "PAUSE":
			tv.state = "paused"
		case "PLAY":
			tv.state = "playing"
		case "SEEK":
			tv.pos = at
		case "SET_VOLUME":
			if m.Volume.Level != nil {
				tv.level = *m.Volume.Level
			}
			if m.Volume.Muted != nil {
				tv.muted = *m.Volume.Muted
			}
		case "EDIT_TRACKS_INFO":
			tv.tracks = m.ActiveTrackIDs
		}
		tv.mu.Unlock()
		switch {
		case m.Type == "PING":
			send("urn:x-cast:com.google.cast.tp.heartbeat", msg{"type": "PONG"})
		case ns == nsReceiver:
			receiver(m.RequestID)
		case ns == nsMedia:
			media(m.RequestID, "")
		}
	}
}
