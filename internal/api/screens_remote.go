package api

import (
	"errors"
	"slices"
	"time"

	"lex/internal/intro"
	"lex/internal/screens"
	"lex/internal/store"
	"lex/internal/stream"
)

// What the remote of a TV (screens.go) has beyond pausing, seeking and
// subtitles: skipping, the next episode, the audio track and the volume. The
// rules are the browser player's (player/skip-segments.js, up-next.js).

// screenSkipCheck is how often the position is compared with the intro and
// the credits, for skipping them automatically. A variable for the tests.
var screenSkipCheck = time.Second

var errStarting = errors.New("still starting on the TV")

// screenExtras is the part of screenPlayView these controls use.
type screenExtras struct {
	ShowID int64 `json:"showId,omitempty"` // of an episode
	// Audio are the file's audio tracks, and AudioTrack the index of the one
	// playing, or -1.
	Audio      []store.Stream `json:"audio"`
	AudioTrack int            `json:"audioTrack"`
	// Skips are the intro and the end credits, those that are known.
	Skips []intro.Segment `json:"skips"`
	// Next names the title that follows ("S01E02"), or is "".
	Next string `json:"next"`
	// Queue are the titles left of a shuffle or playlist, or null when the
	// show's own order decides.
	Queue []int64 `json:"queue"`
	// Volume is null when it can only be changed on the TV.
	Volume *screens.Volume `json:"volume"`
}

// screenRemote is the state of a screenPlay behind these controls, under its
// mutex.
type screenRemote struct {
	audio  int // the audio track chosen here and sent by itself, or -1
	inside int // the one chosen here and switched to inside the whole file, or -1
	// The TV can't choose among the audio tracks, or show the picture
	// subtitles, inside a file.
	audioApart, subsApart bool
	hold                  bool // it was paused: pause again once it is reloaded
	advance               bool // go on to the next title now
	skipped               screenSkipped
	touched               time.Time   // when a seek or another track was last asked for
	following             *store.Item // the title after this one
}

// screenSkipped is what was skipped automatically in this title. Going back
// into it plays it.
type screenSkipped struct{ intro, credits bool }

func (p *screenPlay) extrasLocked() screenExtras {
	v := screenExtras{Audio: []store.Stream{}, AudioTrack: -1, Skips: []intro.Segment{}}
	if p.conn != nil {
		v.Volume = p.conn.Volume()
	}
	v.Queue = p.req.Queue
	cur := p.cur
	if cur == nil {
		return v
	}
	if cur.item.Kind == "episode" {
		v.ShowID = cur.item.ShowID
	}
	v.Audio = nonNil(cur.file.Info.Audio())
	v.AudioTrack = p.playingAudioLocked(cur)
	in, credits := skips(cur)
	for _, seg := range []*intro.Segment{in, credits} {
		if seg != nil {
			v.Skips = append(v.Skips, *seg)
		}
	}
	v.Next = p.nextNameLocked()
	return v
}

// skips returns the intro and the end credits of a title, nil when unknown.
func skips(cur *openedPlan) (in, credits *intro.Segment) {
	if cur.file.Extra != "" {
		return nil, nil
	}
	if i := slices.IndexFunc(cur.segments, func(s intro.Segment) bool { return s.Kind == "intro" }); i >= 0 {
		in = &cur.segments[i]
	}
	return in, intro.Credits(cur.segments, cur.file)
}

// playingAudioLocked is the index of the audio track on the TV, or -1. A
// player that gets the whole file starts with the file's default.
func (p *screenPlay) playingAudioLocked(cur *openedPlan) int {
	if cur.plan.Method != "direct" {
		return cur.plan.Audio
	}
	if p.inside >= 0 {
		return p.inside
	}
	if a := stream.DefaultAudio(cur.file.Info); a != nil {
		return a.Index
	}
	return -1
}

// loaded runs when the TV starts cur, or starts it again.
func (p *screenPlay) loaded(conn screens.Conn, cur *openedPlan) {
	p.mu.Lock()
	hold, inside, sub := p.hold, p.inside, p.req.Subtitle
	p.hold = false
	p.mu.Unlock()
	if cur.plan.Method == "direct" {
		audio := inside < 0 || switchAudio(conn, cur, inside)
		t := cur.file.Info.StreamByIndex(sub)
		subs := t == nil || t.TextSub || !conn.Subtitles() || !errors.Is(conn.SetTrack(sub+1), screens.ErrTracks)
		p.mu.Lock()
		if !audio {
			p.audioApart = true
			p.placeAudioLocked(cur.file, cur.file.Info.StreamByIndex(inside), conn.Formats())
		}
		p.subsApart = p.subsApart || !subs
		// Another stream is needed, unless it plays the right one anyway.
		again := (!audio && p.audio >= 0) || !subs
		if again {
			p.hold, p.reload = hold, true
		}
		p.mu.Unlock()
		if again {
			p.wake()
			return
		}
	}
	if hold {
		conn.Pause()
	}
}

// switchAudio has the TV play another audio track of the whole file it got,
// and reports whether it could be told to.
func switchAudio(conn screens.Conn, cur *openedPlan, idx int) bool {
	all := cur.file.Info.Audio()
	n := slices.IndexFunc(all, func(a store.Stream) bool { return a.Index == idx })
	return n >= 0 && conn.SetAudio(n) == nil
}

// setAudio changes the audio track: inside the file if the TV has it whole
// and can, else with another stream from the same position. Its language also applies to the next episodes.
func (p *screenPlay) setAudio(cur *openedPlan, idx int) error {
	a := cur.file.Info.StreamByIndex(idx)
	if a == nil || a.Type != "audio" {
		return errors.New("that audio track is no longer there")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state == "starting" || p.state == "waiting" {
		return errStarting
	}
	if idx == p.playingAudioLocked(cur) {
		return nil
	}
	conn := p.conn
	p.mu.Unlock()
	formats := conn.Formats()
	p.mu.Lock()
	if cur.plan.Method == "direct" && formats.PlaysAudio(a.Codec) {
		p.mu.Unlock()
		ok := switchAudio(conn, cur, idx)
		p.mu.Lock()
		if p.cur != cur {
			return errStarting // it went on to something else meanwhile
		}
		if ok {
			p.inside = idx
			if a.Language != "" {
				p.req.AudioLang = a.Language
			}
			return nil
		}
		p.audioApart = true
	}
	p.placeAudioLocked(cur.file, a, formats)
	if a.Language != "" {
		p.req.AudioLang = a.Language
	}
	p.hold = p.state == "paused"
	p.setLocked("starting", p.positionLocked())
	p.reload = true
	return nil
}

// playNext goes on to the next title before this one ends.
func (p *screenPlay) playNext() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.state == "starting" || p.state == "waiting":
		return errStarting
	case p.following == nil:
		return errors.New("there's nothing to play next")
	}
	p.advance = true
	p.setLocked("starting", p.positionLocked())
	return nil
}

func setMuted(conn screens.Conn, muted bool) error {
	v := conn.Volume()
	if v == nil {
		return screens.ErrVolume
	}
	if !v.Known {
		// Muting is silence for some players: the level to go back to
		// would be a guess, maybe a loud one.
		return errors.New("set the volume first")
	}
	return conn.SetVolume(v.Level, muted)
}

// autoSkip skips the intro and the credits for viewers who want that, once
// each. With a title after it the credits lead there, if that is wanted
// too; without autoplay they play.
func (p *screenPlay) autoSkip(conn screens.Conn, cur *openedPlan) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.state != "playing" || !(p.req.SkipIntro || p.req.SkipCredits) {
		return
	}
	t := p.positionLocked()
	inside := func(s *intro.Segment) bool { return s != nil && t >= s.Start-0.5 && t < s.End-1.5 }
	in, credits := skips(cur)
	to := 0.0
	switch {
	case p.req.SkipIntro && !p.skipped.intro && inside(in):
		p.skipped.intro = true
		to = in.End
	case !p.req.SkipCredits || p.skipped.credits || credits == nil:
		return
	case p.following != nil:
		if p.req.Autoplay && p.alone < unattendedMax && t >= credits.Start {
			p.skipped.credits, p.advance = true, true
		}
		return
	case inside(credits):
		p.skipped.credits = true
		to = credits.End
	default:
		return
	}
	// Credits that run to the end finish the title; after others something
	// may follow.
	if d := cur.plan.Duration; d > 0 {
		to = min(to, d-1)
	}
	p.touched = time.Now()
	p.mu.Unlock()
	err := conn.Seek(to)
	p.mu.Lock()
	if err == nil {
		p.setLocked(p.state, to)
	}
}
