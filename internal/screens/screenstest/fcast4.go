package screenstest

import (
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"sync"
	"testing"

	"lex/internal/flat"
)

// NewFCast4 starts an FCast v4 receiver. Its file has a subtitle track of
// its own, numbered 0; ones it is sent follow.
func NewFCast4(t testing.TB) *TV {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cert, key := certificate(t)
	tv := &TV{Key: key, level: 0.5}
	conf := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	return start(t, ln, tv, func(c net.Conn) { tv.fcast4(c, conf) })
}

func packet(op byte, body []byte) []byte {
	return append(append(binary.LittleEndian.AppendUint32(nil, uint32(len(body)+1)), op), body...)
}

func readPacket(c net.Conn) (byte, []byte) {
	var n uint32
	if binary.Read(c, binary.LittleEndian, &n) != nil || n < 1 || n > 512<<10 {
		return 0, nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(c, b); err != nil {
		return 0, nil
	}
	return b[0], b[1:]
}

func (tv *TV) fcast4(raw net.Conn, conf *tls.Config) {
	raw.Write(packet(11, []byte(`{"version":4}`)))
	if op, _ := readPacket(raw); op != 11 {
		raw.Close()
		return
	}
	c := tls.Server(raw, conf)
	var wmu sync.Mutex
	put := func(b []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		c.Write(b)
	}
	send := func(typ uint8, body flat.Table) { put(packet(20, flat.Encode(flat.Table{typ, body}))) }
	seconds := func(s float64) uint64 { return uint64(s * 1e6) }
	var smu sync.Mutex // or an older state could be sent after a newer one
	state := func(op string) {
		smu.Lock()
		defer smu.Unlock()
		st, pos, _ := tv.Now()
		send(2, flat.Table{seconds(pos), seconds(100)})
		n := map[string]uint8{"": 0, "buffering": 1, "playing": 2, "paused": 3}[st]
		if op == "finished" {
			n = 4
		}
		send(4, flat.Table{n})
	}
	loadNum := uint32(0)
	volume := func() {
		level, _ := tv.Volume()
		send(3, flat.Table{float32(level)})
	}
	defer tv.join(raw, func(op string) {
		if op == "volume" {
			volume()
			return
		}
		if op == "speed" {
			tv.mu.Lock()
			v := tv.speed
			tv.mu.Unlock()
			send(5, flat.Table{float32(v)})
			return
		}
		if op == "next" {
			send(15, flat.Table{uint8(1), flat.Table{uint8(1)}})
		}
		state(op) // FCast's own player goes idle before it says why
		if op == "error" {
			tv.mu.Lock()
			n := loadNum
			tv.mu.Unlock()
			send(23, flat.Table{uint8(12), n})
		}
	})()
	var names []string
	list := func() {
		track := func(id int, name string, kind uint8) flat.Table {
			return flat.Table{uint32(id), "und", name, kind, flat.Table{}}
		}
		var l []flat.Table
		if tv.SubTracks >= 0 {
			l = append(l, track(0, "", 3))
		}
		for i := range tv.SubTracks {
			l = append(l, track(200+i, "", 3))
		}
		for i := range tv.AudioTracks {
			l = append(l, track(100+i, "", 2))
		}
		for i, n := range names {
			l = append(l, track(i+1, n, 3))
		}
		send(13, flat.Table{l})
	}
	selected := func(kind uint8) {
		tv.mu.Lock()
		id, subs := tv.audio+100, tv.tracks
		tv.mu.Unlock()
		switch {
		case kind == 1:
			send(14, flat.Table{uint32(id), kind})
		case len(subs) == 0:
			send(14, flat.Table{nil, kind})
		default:
			send(14, flat.Table{uint32(subs[0]), kind})
		}
	}
	set := func(kind uint8, id int) {
		tv.mu.Lock()
		if kind == 1 {
			tv.audio = id - 100
		} else if tv.tracks = nil; id >= 0 {
			tv.tracks = []int{id}
		}
		tv.mu.Unlock()
		selected(kind)
	}
	tv.mu.Lock()
	tv.pick = set
	tv.mu.Unlock()
	send(7, flat.Table{flat.Table{"Test TV", tv.Player, tv.Version}, flat.Table{flat.Table{nil, nil, tv.CanVideo, tv.CanAudio, tv.CanSubs, nil, nil, true}}})
	if tv.Blocks {
		readPacket(c)
		send(23, flat.Table{uint8(7), uint32(1)})
		return
	}
	volume()
	if tv.Greet != "" {
		item := func(url string) flat.Table { return flat.Table{flat.Table{"video/mp4", url}} }
		send(1, flat.Table{uint8(2), flat.Table{[]flat.Table{item("before"), item(tv.Greet)}, uint8(1), true}})
	}
	if tv.App != "" {
		send(4, flat.Table{uint8(2)})
	} else {
		state("")
	}
	type pkt struct {
		op   byte
		body []byte
	}
	in := make(chan pkt)
	gone := make(chan struct{})
	defer close(gone)
	go func() {
		defer close(in)
		for {
			op, body := readPacket(c)
			if op == 0 {
				return
			}
			select {
			case in <- pkt{op, body}:
			case <-gone:
				return
			}
		}
	}()
	for num := uint32(1); ; num++ {
		x, ok := <-in
		if !ok {
			return
		}
		op, body := x.op, x.body
		if op == 12 {
			put(packet(13, nil))
		}
		if op != 20 {
			continue
		}
		p := flat.Decode(body)
		m := p.Table(1)
		switch p.Uint8(0) {
		case 1: // Load
			item := m.Table(1)
			var next *Load
			autoplay := false
			if m.Uint8(0) == 2 {
				if tv.NoQueues {
					send(23, flat.Table{uint8(6), num})
					continue
				}
				l := item.Tables(0)
				autoplay = item.Bool(2)
				if len(l) > 1 {
					n := read4(l[1].Table(0))
					next = &n
				}
				item = l[0].Table(0)
			}
			load := num
			for asking := tv.Ask != nil; asking; {
				select {
				case x, ok := <-in:
					if !ok {
						return
					}
					num++
					if x.op == 20 && flat.Decode(x.body).Uint8(0) == 8 {
						tv.mu.Lock()
						tv.withdrawn = true
						tv.mu.Unlock()
						return
					}
				case ok := <-tv.Ask:
					if !ok {
						send(23, flat.Table{uint8(7), load})
						return
					}
					asking = false
				}
			}
			tv.mu.Lock()
			loadNum = load
			tv.mu.Unlock()
			names = nil
			got := read4(item)
			got.Next, got.Autoplay, got.Tracks = next, autoplay, []int{0}
			tv.mu.Lock()
			tv.audio = 0
			tv.mu.Unlock()
			if why := tv.load(got); why != "" {
				send(23, flat.Table{uint8(5), load})
				continue
			}
			send(4, flat.Table{uint8(1)})
			// FCast's own player starts at 0 for a moment.
			send(2, flat.Table{uint64(0), seconds(100)})
			send(4, flat.Table{uint8(2)})
			state("")
			list()
			selected(1)
			selected(2)
		case 3: // VolumeChanged
			tv.mu.Lock()
			tv.level = math.Round(float64(m.Float32(0))*1000) / 1000
			tv.mu.Unlock()
			volume()
		case 2, 4, 8: // ProgressChanged, PlaybackStateChanged, StopPlayback
			tv.mu.Lock()
			switch {
			case p.Uint8(0) == 2:
				tv.pos = float64(m.Uint64(0)) / 1e6
			case p.Uint8(0) == 8:
				tv.state = ""
			default:
				tv.state = map[uint8]string{2: "playing", 3: "paused"}[m.Uint8(0)]
			}
			tv.mu.Unlock()
			if p.Uint8(0) != 8 {
				state("")
			}
		case 14: // ChangeTrack
			id := -1
			if m.Has(0) {
				id = int(m.Uint32(0))
			}
			set(m.Uint8(1), id)
		case 16: // AddSubtitleSource
			names = append(names, m.String(2))
			tv.mu.Lock()
			tv.subs = append(tv.subs, m.String(0))
			tv.tracks = []int{len(names)}
			tv.mu.Unlock()
			list()
			selected(2)
		}
	}
}

func read4(item flat.Reader) Load {
	l := Load{URL: item.String(1), Mime: item.String(0), Title: item.String(6), Start: float64(item.Uint64(2)) / 1e6,
		Art: item.String(7), Volume: float64(item.Float32(3)), Speed: float64(item.Float32(4))}
	if item.Uint8(8) == 1 {
		for _, c := range item.Table(9).Tables(0) {
			at := float64(c.Uint64(0)) / 1e6
			s := fmt.Sprintf("%g-%g %s", at, at+float64(c.Uint64(1))/1e6, c.String(2))
			if c.Has(3) {
				s += " (" + c.String(3) + ")"
			}
			l.Chapters = append(l.Chapters, s)
		}
	}
	return l
}

// PickAudio and PickSubtitle choose a track with an FCast v4 TV's own remote:
// the nth of the file's audio tracks, or a subtitle by number (-1 for none).
func (tv *TV) PickAudio(n int)     { tv.picker()(1, 100+n) }
func (tv *TV) PickSubtitle(id int) { tv.picker()(2, id) }

func (tv *TV) picker() func(uint8, int) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return tv.pick
}

// Withdrawn reports whether a sender took back a Load the TV asked about.
func (tv *TV) Withdrawn() bool {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return tv.withdrawn
}

// Audio returns which of the file's audio tracks the TV plays, from 0.
func (tv *TV) Audio() int {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return tv.audio
}

// Subtitles returns the addresses of the subtitle files the TV was sent.
func (tv *TV) Subtitles() []string {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return append([]string(nil), tv.subs...)
}
