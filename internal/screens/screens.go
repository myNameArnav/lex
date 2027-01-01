// Package screens finds the TVs on the local network and plays media on
// them, so the server can drive a TV itself with no browser left open. It
// speaks two protocols: Google Cast (castv2.go) and FCast, an open one
// (fcast4.go, and fcast.go for players that only know version 3 of it).
//
// The TV fetches the media from the server itself; only commands and
// positions go over the connection here.
package screens

import (
	"errors"
	"net"
	"time"
)

// Kinds of device.
const (
	Cast  = "cast"
	FCast = "fcast"
)

// Device is a TV that answered a search.
type Device struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model,omitempty"`
	Kind  string `json:"kind"`
	Addr  string `json:"-"` // host:port
	// Key is the fingerprint of the TV's public key (FCast v4), or "". The
	// connection is encrypted to that key and fails with any other.
	// It isn't remembered: FCast's own player makes a new one each time it
	// starts.
	Key string `json:"-"`
	// Added: by address (added.go), rather than found.
	Added bool `json:"added,omitempty"`
	// MAC is its hardware address, to wake it up, or "" if unknown.
	MAC string `json:"-"`
}

// Media is something to play. URLs are absolute, as the TV fetches them.
type Media struct {
	URL      string
	Mime     string
	Title    string
	Subtitle string // second line
	Duration float64
	Start    float64
	// Segments is the HLS segment format (ts or m4s), "" when not HLS.
	Segments string
	// Tracks are text subtitles the TV can switch between; Track is the ID
	// of the one shown, or 0.
	Tracks []Track
	Track  int
	// Audio and Subs are the tracks inside the file, in order, when the TV
	// gets the file as it is.
	Audio, Subs []FileTrack
	Art         string // a picture for it
	Chapters    []Chapter
	// Next is what follows, for a TV that shows that and can go on to it
	// (state Next); by itself with Autoplay.
	Next     *Next
	Autoplay bool
}

// Chapter is a part of the video. Skip is what a button to skip it says, or "".
type Chapter struct {
	Start, End  float64
	Title, Skip string
}

// Next is the title after a Media. The TV may start on it before it gets a
// Load for it.
type Next struct{ URL, Mime, Title, Art string }

// Track is a subtitle track. IDs start at 1.
type Track struct {
	ID       int
	URL      string // of a text file, or "" when it is only in the video
	InFile   int    // its place in Media.Subs, from 1, if the TV can show that; else 0
	Name     string
	Language string
}

// FileTrack is a track inside a file.
type FileTrack struct{ Codec, Title string }

// State is what the TV is doing.
type State string

const (
	Playing   State = "playing"
	Paused    State = "paused"
	Buffering State = "buffering"
	Ended     State = "ended"  // played to the end
	Failed    State = "failed" // the TV reported an error (Status.Reason)
	Closed    State = "closed" // stopped on the TV, or something else took over
	Lost      State = "lost"   // the connection dropped
	Advanced  State = "next"   // the TV went on to Media.Next, and is paused there
	// Waiting: the TV hasn't said anything about a Load. It is probably
	// asking whether this server may play on it.
	Waiting State = "waiting"
)

// Final reports whether no more status follows for the media.
func (s State) Final() bool {
	return s == Ended || s == Failed || s == Closed || s == Lost || s == Advanced
}

// Status is a report from the TV.
type Status struct {
	State    State
	Position float64
	Reason   string
	// Stay: it Ended and the TV chose not to go on to Media.Next.
	Stay   bool
	Format bool // Failed because the TV can't play this kind of file
}

// Conn is a connection to a TV. Its methods may be called from several
// goroutines.
type Conn interface {
	// LocalIP is this server's address as the TV sees it.
	LocalIP() net.IP
	// Busy names what the TV is showing that Load would replace, or "".
	Busy() string
	// Load starts media, replacing what this connection played before.
	Load(Media) error
	Pause() error
	Resume() error
	Seek(seconds float64) error
	// Subtitles reports whether SetTrack works on this TV.
	Subtitles() bool
	// SetTrack shows the subtitle track with this ID, or none for 0.
	SetTrack(id int) error
	// SetAudio plays the nth (from 0) of Media.Audio. ErrTracks if the TV
	// can't, or lists others.
	SetAudio(n int) error
	// Selected is what the TV plays now, which its own remote may have
	// changed: the place in Media.Audio, and the ID of the subtitles or 0 for
	// none. Each is -1 when it isn't known.
	Selected() (audio, subtitle int)
	// Formats is what the TV says it can decode.
	Formats() Formats
	// Volume is how loud the TV is (volume.go), or nil when that can't be
	// set from here.
	Volume() *Volume
	// SetVolume sets the level, 0 to 1, and whether the TV is muted. A muted
	// TV keeps its level.
	SetVolume(level float64, muted bool) error
	// Asks reports whether the player asks by itself if someone is still
	// watching, when it has gone from title to title for long.
	Asks() bool
	// Stop ends playback and gives the screen back.
	Stop() error
	// Rejoin takes over what old, a lost connection to the same TV, was
	// playing.
	Rejoin(old Conn) error
	Close()
}

// ErrTracks: the device has no way to switch this track from here.
var ErrTracks = errors.New("choose the track on the TV")

// ErrNotAllowed: whoever is at the TV didn't let this server play on it.
var ErrNotAllowed = errors.New("it wasn't allowed on the TV")

// ErrVolume: the TV's volume can't be set from here.
var ErrVolume = errors.New("change the volume on the TV")

// ErrFormat: the TV can't play this kind of file.
var ErrFormat = errors.New("it doesn't support the format")

// ErrClosed answers a command after the connection ended.
var ErrClosed = errors.New("the TV closed the connection")

var errStarting = errors.New("still starting on the TV")

const (
	dialTimeout = 5 * time.Second
	pingEvery   = 5 * time.Second
	// silence is how long a TV may say nothing (it answers pings) before
	// the connection counts as lost.
	silence = 20 * time.Second
)

// Dial connects to d. on receives what the TV reports, in order, and must
// not block. Only Waiting may come at the same time as something else.
func Dial(d Device, on func(Status)) (Conn, error) {
	if d.Kind == FCast && d.Key != "" {
		return dialFCast4(d.Addr, d.Key, on)
	}
	if d.Kind == FCast {
		return dialFCast(d.Addr, on)
	}
	return dialCast(d.Addr, on)
}

func localIP(c net.Conn) net.IP {
	if a, ok := c.LocalAddr().(*net.TCPAddr); ok {
		return a.IP
	}
	return nil
}
