package store

import "time"

// ScreenLimits is what a TV turned out not to manage: it failed on that,
// then played without it. Nothing a TV says beforehand tells.
type ScreenLimits struct {
	// Stereo and H264 are when the TV last failed on surround sound, and on
	// video other than H.264 to 1080p (unix time; 0 never).
	Stereo int64 `json:"stereo,omitempty"`
	H264   int64 `json:"h264,omitempty"`
}

// screenLimitTTL is how long a limit is believed, in case the file was at
// fault, or the TV has been updated since.
const screenLimitTTL = 60 * 24 * time.Hour

const screenLimitsKey = "screens"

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
