package screens

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// The Cast v2 protocol: TLS to the device, then length-prefixed CastMessage
// protobufs whose payload is JSON. The message has six fields, so it is
// encoded by hand rather than with a protobuf dependency.

const (
	nsConn     = "urn:x-cast:com.google.cast.tp.connection"
	nsBeat     = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsReceiver = "urn:x-cast:com.google.cast.receiver"
	nsMedia    = "urn:x-cast:com.google.cast.media"

	castApp      = "CC1AD845" // Google's Default Media Receiver
	castBackdrop = "E8C28D3C" // the idle screen of older devices
	castSender   = "sender-lex"
	castPlatform = "receiver-0"

	castAsk  = 15 * time.Second
	castLoad = 60 * time.Second // the first segments may need transcoding
	castMax  = 1 << 20          // largest message accepted
)

type msg = map[string]any

type castApplication struct {
	AppID        string `json:"appId"`
	DisplayName  string `json:"displayName"`
	SessionID    string `json:"sessionId"`
	TransportID  string `json:"transportId"`
	IsIdleScreen bool   `json:"isIdleScreen"`
}

type castMediaStatus struct {
	MediaSessionID int     `json:"mediaSessionId"`
	PlayerState    string  `json:"playerState"`
	IdleReason     string  `json:"idleReason"`
	CurrentTime    float64 `json:"currentTime"`
}

// castReply is any message from the device, with the fields used here.
type castReply struct {
	Type      string          `json:"type"`
	RequestID int             `json:"requestId"`
	Reason    string          `json:"reason"`
	Code      int             `json:"detailedErrorCode"`
	Status    json.RawMessage `json:"status"`
}

func (r castReply) app() castApplication {
	var st struct {
		Applications []castApplication `json:"applications"`
	}
	json.Unmarshal(r.Status, &st)
	if len(st.Applications) == 0 {
		return castApplication{}
	}
	return st.Applications[0]
}

func (r castReply) media() (castMediaStatus, bool) {
	var l []castMediaStatus
	if json.Unmarshal(r.Status, &l) != nil || len(l) == 0 {
		return castMediaStatus{}, false
	}
	return l[0], true
}

type castConn struct {
	c    net.Conn
	on   func(Status)
	dead chan struct{}
	wmu  sync.Mutex // serialises writes

	mu      sync.Mutex
	next    int
	waiting map[int]chan castReply
	app     castApplication // the receiver this connection launched
	media   int             // mediaSessionId, 0 while nothing is loaded
	closing bool
	pos     float64
	vol     *Volume
}

func dialCast(addr string, on func(Status)) (*castConn, error) {
	// Cast devices have self-signed certificates that no authority vouches
	// for, and are found by an unauthenticated search in the first place.
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: dialTimeout}, "tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return nil, err
	}
	k := &castConn{c: c, on: on, dead: make(chan struct{}), waiting: map[int]chan castReply{}}
	go k.read()
	go k.beat()
	if err := k.send(castPlatform, nsConn, msg{"type": "CONNECT"}); err != nil {
		k.Close()
		return nil, err
	}
	return k, nil
}

func (k *castConn) LocalIP() net.IP { return localIP(k.c) }

func (k *castConn) Close() {
	k.mu.Lock()
	k.closing = true
	k.mu.Unlock()
	k.c.Close()
}

// beat keeps the connection alive, and asks for the position, which the
// device otherwise only reports when something changes.
func (k *castConn) beat() {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-k.dead:
			return
		case <-t.C:
		}
		k.send(castPlatform, nsBeat, msg{"type": "PING"})
		k.mu.Lock()
		tv, media := k.app.TransportID, k.media
		k.next++
		id := k.next
		k.mu.Unlock()
		if media != 0 {
			k.send(tv, nsMedia, msg{"type": "GET_STATUS", "requestId": id})
		}
	}
}

func (k *castConn) Busy() string {
	r, err := k.ask(castPlatform, nsReceiver, msg{"type": "GET_STATUS"}, castAsk)
	if err != nil {
		return ""
	}
	a := r.app()
	if a.AppID == "" || a.IsIdleScreen || a.AppID == castBackdrop {
		return ""
	}
	if a.DisplayName == "" {
		return "another app"
	}
	return a.DisplayName
}

func (k *castConn) Load(m Media) error {
	k.mu.Lock()
	k.media = 0
	app := k.app
	k.mu.Unlock()
	if app.SessionID == "" {
		r, err := k.ask(castPlatform, nsReceiver, msg{"type": "LAUNCH", "appId": castApp}, castLoad)
		if err != nil {
			return err
		}
		if app = r.app(); r.Type != "RECEIVER_STATUS" || app.AppID != castApp {
			return fmt.Errorf("the TV didn't start its player (%s)", r.Type)
		}
		k.mu.Lock()
		k.app = app
		k.mu.Unlock()
		if err := k.send(app.TransportID, nsConn, msg{"type": "CONNECT"}); err != nil {
			return err
		}
	}
	info := msg{
		"contentId": m.URL, "contentUrl": m.URL, "contentType": m.Mime, "streamType": "BUFFERED",
		"metadata": msg{"metadataType": 0, "title": m.Title, "subtitle": m.Subtitle},
	}
	if m.Duration > 0 {
		info["duration"] = m.Duration
	}
	switch m.Segments {
	case "":
	case "m4s":
		info["hlsSegmentFormat"], info["hlsVideoSegmentFormat"] = "fmp4", "fmp4"
	default:
		info["hlsSegmentFormat"], info["hlsVideoSegmentFormat"] = "ts", "mpeg2_ts"
	}
	tracks := []msg{}
	for _, t := range m.Tracks {
		tracks = append(tracks, msg{"trackId": t.ID, "type": "TEXT", "subtype": "SUBTITLES", "trackContentId": t.URL,
			"trackContentType": "text/vtt", "name": t.Name, "language": t.Language})
	}
	info["tracks"] = tracks
	info["textTrackStyle"] = msg{"foregroundColor": "#FFFFFFFF", "backgroundColor": "#00000000", "edgeType": "OUTLINE", "edgeColor": "#000000FF", "fontScale": 1}
	r, err := k.ask(app.TransportID, nsMedia, msg{"type": "LOAD", "autoplay": true, "currentTime": m.Start, "media": info, "activeTrackIds": activeTracks(m.Track)}, castLoad)
	if err != nil {
		return err
	}
	st, ok := r.media()
	if r.Type != "MEDIA_STATUS" || !ok {
		return fmt.Errorf("the TV couldn't load the stream (%s)", r.fault())
	}
	k.mu.Lock()
	k.media = st.MediaSessionID
	k.pos = m.Start
	k.mu.Unlock()
	k.report(st)
	return nil
}

func (r castReply) fault() string {
	switch {
	case r.Code != 0:
		return fmt.Sprintf("error %d", r.Code)
	case r.Reason != "":
		return r.Reason
	}
	return r.Type
}

func activeTracks(id int) []int {
	if id == 0 {
		return []int{}
	}
	return []int{id}
}

func (k *castConn) Pause() error  { return k.command(msg{"type": "PAUSE"}) }
func (k *castConn) Resume() error { return k.command(msg{"type": "PLAY"}) }
func (k *castConn) Seek(t float64) error {
	return k.command(msg{"type": "SEEK", "currentTime": t})
}
func (k *castConn) Subtitles() bool                 { return true }
func (k *castConn) SetAudio(int) error              { return ErrTracks }
func (k *castConn) Selected() (audio, subtitle int) { return -1, -1 }
func (k *castConn) Formats() Formats                { return Formats{} }

func (k *castConn) SetTrack(id int) error {
	return k.command(msg{"type": "EDIT_TRACKS_INFO", "activeTrackIds": activeTracks(id)})
}

func (k *castConn) Stop() error {
	k.mu.Lock()
	s := k.app.SessionID
	k.app, k.media = castApplication{}, 0
	k.mu.Unlock()
	if s == "" {
		return nil
	}
	_, err := k.ask(castPlatform, nsReceiver, msg{"type": "STOP", "sessionId": s}, castAsk)
	return err
}

func (k *castConn) Rejoin(old Conn) error {
	o, ok := old.(*castConn)
	if !ok {
		return ErrClosed
	}
	o.mu.Lock()
	app, media, pos := o.app, o.media, o.pos
	o.mu.Unlock()
	r, err := k.ask(castPlatform, nsReceiver, msg{"type": "GET_STATUS"}, castAsk)
	if err != nil {
		return err
	}
	if app.SessionID == "" || media == 0 || r.app().SessionID != app.SessionID {
		return ErrClosed
	}
	if err := k.send(app.TransportID, nsConn, msg{"type": "CONNECT"}); err != nil {
		return err
	}
	k.mu.Lock()
	k.app, k.media, k.pos = app, media, pos
	k.mu.Unlock()
	_, err = k.ask(app.TransportID, nsMedia, msg{"type": "GET_STATUS"}, castAsk)
	return err
}

// command sends a request about the loaded media and checks the answer.
func (k *castConn) command(m msg) error {
	k.mu.Lock()
	tv, media := k.app.TransportID, k.media
	k.mu.Unlock()
	if media == 0 {
		return errStarting
	}
	m["mediaSessionId"] = media
	r, err := k.ask(tv, nsMedia, m, castAsk)
	if err != nil {
		return err
	}
	if r.Type != "MEDIA_STATUS" {
		return fmt.Errorf("the TV refused (%s)", r.fault())
	}
	return nil
}

func protoString(b []byte, field int, s string) []byte {
	b = append(b, byte(field<<3|2))
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func castEncode(from, to, ns string, m any) []byte {
	j, _ := json.Marshal(m)
	b := []byte{0, 0, 0, 0, 1 << 3, 0} // room for the length; protocol_version CASTV2_1_0
	b = protoString(b, 2, from)
	b = protoString(b, 3, to)
	b = protoString(b, 4, ns)
	b = append(b, 5<<3, 0) // payload_type STRING
	b = protoString(b, 6, string(j))
	binary.BigEndian.PutUint32(b, uint32(len(b)-4))
	return b
}

// castDecode reads one message: who it is from, its namespace and payload.
func castDecode(r io.Reader) (from, ns string, payload []byte, err error) {
	var n uint32
	if err = binary.Read(r, binary.BigEndian, &n); err != nil {
		return
	}
	if n > castMax {
		err = errors.New("message too large")
		return
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(r, b); err != nil {
		return
	}
	for len(b) > 0 {
		tag, t := binary.Uvarint(b)
		if t <= 0 {
			break
		}
		b = b[t:]
		v, w := binary.Uvarint(b)
		if w <= 0 {
			break
		}
		b = b[w:]
		if tag&7 != 2 {
			continue
		}
		if v > uint64(len(b)) {
			break
		}
		switch tag >> 3 {
		case 2:
			from = string(b[:v])
		case 4:
			ns = string(b[:v])
		case 6:
			payload = b[:v]
		}
		b = b[v:]
	}
	return
}

func (k *castConn) send(to, ns string, m any) error {
	k.wmu.Lock()
	defer k.wmu.Unlock()
	k.c.SetWriteDeadline(time.Now().Add(castAsk))
	_, err := k.c.Write(castEncode(castSender, to, ns, m))
	return err
}

// ask sends a request and waits for the reply to it.
func (k *castConn) ask(to, ns string, m msg, wait time.Duration) (castReply, error) {
	ch := make(chan castReply, 1)
	k.mu.Lock()
	k.next++
	id := k.next
	k.waiting[id] = ch
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		delete(k.waiting, id)
		k.mu.Unlock()
	}()
	m["requestId"] = id
	if err := k.send(to, ns, m); err != nil {
		return castReply{}, ErrClosed
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-k.dead:
		return castReply{}, ErrClosed
	case <-t.C:
		return castReply{}, errors.New("the TV didn't answer")
	}
}

func (k *castConn) read() {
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
		from, ns, payload, err := castDecode(k.c)
		if err != nil {
			return
		}
		var r castReply
		if json.Unmarshal(payload, &r) != nil {
			continue
		}
		if r.Type == "PING" {
			k.send(from, nsBeat, msg{"type": "PONG"})
			continue
		}
		k.mu.Lock()
		ch := k.waiting[r.RequestID]
		delete(k.waiting, r.RequestID)
		app, media := k.app, k.media
		k.mu.Unlock()
		if ns == nsReceiver && r.Type == "RECEIVER_STATUS" {
			k.keepVolume(r)
		}
		if ch != nil {
			ch <- r
		}
		switch {
		case ns == nsReceiver && r.Type == "RECEIVER_STATUS" && app.SessionID != "" && r.app().SessionID != app.SessionID,
			ns == nsConn && r.Type == "CLOSE" && from == app.TransportID && app.TransportID != "":
			// Another app took the screen, or this one was closed.
			k.finish(Status{State: Closed})
		case ns != nsMedia || media == 0:
			// Nothing loaded yet: Load reports how that went.
		case r.Type == "ERROR":
			k.finish(Status{State: Failed, Reason: r.fault()})
		default:
			if st, ok := r.media(); ok && r.Type == "MEDIA_STATUS" && st.MediaSessionID == media {
				k.report(st)
			}
		}
	}
}

// finish reports the end of the loaded media, once.
func (k *castConn) finish(st Status) {
	k.mu.Lock()
	had := k.media != 0 || (st.State == Closed && k.app.SessionID != "")
	k.media = 0
	if st.State == Closed {
		k.app = castApplication{}
	}
	st.Position = k.pos
	k.mu.Unlock()
	if had {
		k.on(st)
	}
}

func (k *castConn) report(st castMediaStatus) {
	if st.PlayerState == "IDLE" {
		switch st.IdleReason {
		case "FINISHED":
			k.finish(Status{State: Ended})
		case "ERROR":
			k.finish(Status{State: Failed, Reason: "playback stopped with an error"})
		case "CANCELLED", "INTERRUPTED":
			k.finish(Status{State: Closed})
		}
		return
	}
	k.mu.Lock()
	k.pos = st.CurrentTime
	k.mu.Unlock()
	state := map[string]State{"PLAYING": Playing, "PAUSED": Paused}[st.PlayerState]
	if state == "" {
		state = Buffering
	}
	k.on(Status{State: state, Position: st.CurrentTime})
}
