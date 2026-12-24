package store

import (
	"slices"
	"time"
)

// ScreenLimits is what a TV turned out not to manage: it failed on that,
// then played without it. Nothing a TV says beforehand tells.
type ScreenLimits struct {
	// Stereo and H264 are when the TV last failed on surround sound, and on
	// video other than H.264 to 1080p (unix time; 0 never).
	Stereo int64 `json:"stereo,omitempty"`
	H264   int64 `json:"h264,omitempty"`
	// Refuses is when the TV last said it can't play a kind of video as it
	// is (named by the API), and Plays those it did play.
	Refuses map[string]int64 `json:"refuses,omitempty"`
	Plays   map[string]int64 `json:"plays,omitempty"`
}

// CanPlay remembers whether the TV plays a kind of video, and reports
// whether that is news. One that it has played before isn't given up for a
// file it can't: the file may be at fault.
func (l *ScreenLimits) CanPlay(kind string, ok bool) bool {
	now := time.Now().Unix()
	if ok {
		if l.Plays[kind] > 0 {
			return false
		}
		delete(l.Refuses, kind)
		if l.Plays == nil {
			l.Plays = map[string]int64{}
		}
		l.Plays[kind] = now
		return true
	}
	if l.Plays[kind] > 0 || l.Refuses[kind] > 0 {
		return false
	}
	if l.Refuses == nil {
		l.Refuses = map[string]int64{}
	}
	l.Refuses[kind] = now
	return true
}

// screenLimitTTL is how long a limit is believed, in case the file was at
// fault, or the TV has been updated since.
const screenLimitTTL = 60 * 24 * time.Hour

const screenLimitsKey = "screens"

// AddedScreen is a TV that an admin added by address.
type AddedScreen struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Addr string `json:"addr"`
	Key  string `json:"key"` // fingerprint of the key it had then
}

const addedScreensKey = "screens-added"

// AddedScreens lists the TVs added by address.
func (s *Store) AddedScreens() []AddedScreen {
	var l []AddedScreen
	raw, _ := s.getKV(addedScreensKey)
	jsonInto(raw, &l)
	return l
}

// AddScreen adds a TV, in place of the one with the same id.
func (s *Store) AddScreen(a AddedScreen) error {
	return s.editScreens(a.ID, &a)
}

// RemoveScreen forgets a TV added by address.
func (s *Store) RemoveScreen(id string) error { return s.editScreens(id, nil) }

func (s *Store) editScreens(id string, with *AddedScreen) error {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	l := slices.DeleteFunc(s.AddedScreens(), func(a AddedScreen) bool { return a.ID == id })
	if with != nil {
		l = append(l, *with)
	}
	return s.setKV(addedScreensKey, jsonString(l))
}

// SeenScreen is a TV that something was played on. It stays in the list while
// it sleeps and doesn't answer a search.
type SeenScreen struct {
	AddedScreen
	// Added: it was added by address, and is only listed while that stands.
	Added bool   `json:"added,omitempty"`
	MAC   string `json:"mac"` // hardware address, to wake it up
	At    int64  `json:"at"`  // last played on (unix time)
}

const seenScreensKey = "screens-seen"

// SeenScreens lists the TVs played on in the last two months.
func (s *Store) SeenScreens() []SeenScreen {
	var l []SeenScreen
	raw, _ := s.getKV(seenScreensKey)
	jsonInto(raw, &l)
	old := time.Now().Add(-screenLimitTTL).Unix()
	return slices.DeleteFunc(l, func(a SeenScreen) bool { return a.At < old })
}

// SawScreen remembers a TV that something is played on.
func (s *Store) SawScreen(a SeenScreen) error {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	a.At = time.Now().Unix()
	l := slices.DeleteFunc(s.SeenScreens(), func(b SeenScreen) bool { return a.ID == b.ID || (a.Key != "" && a.Key == b.Key) })
	return s.setKV(seenScreensKey, jsonString(append(l, a)))
}

func (s *Store) screenLimits() map[string]ScreenLimits {
	m := map[string]ScreenLimits{}
	raw, _ := s.getKV(screenLimitsKey)
	jsonInto(raw, &m)
	return m
}

// ScreenLimits returns the limits known for the TV with this id.
func (s *Store) ScreenLimits(id string) ScreenLimits {
	l := s.screenLimits()[id]
	old := time.Now().Add(-screenLimitTTL).Unix()
	if l.Stereo < old {
		l.Stereo = 0
	}
	if l.H264 < old {
		l.H264 = 0
	}
	for kind, at := range l.Refuses {
		if at < old {
			delete(l.Refuses, kind)
		}
	}
	return l
}

// SetScreenLimits remembers the limits of the TV with this id.
func (s *Store) SetScreenLimits(id string, l ScreenLimits) error {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	m := s.screenLimits()
	m[id] = l
	return s.setKV(screenLimitsKey, jsonString(m))
}
