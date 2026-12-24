// Package quiet decides when heavy background work (seek previews, intro
// and credits detection) may run: during the admin's quiet hours, and
// optionally outside them while nothing is playing. On a small server that
// keeps playback smooth while people watch and does the heavy lifting when
// the machine would otherwise be idle.
package quiet

import "time"

// Settings are the admin's quiet hours. Start and End are "HH:MM" in
// Timezone (an IANA name such as "Europe/Berlin"; empty means the server's
// own). End may be earlier than Start for a window that spans midnight;
// equal times mean all day.
type Settings struct {
	Enabled  bool
	Start    string
	End      string
	WhenIdle bool // also run outside the window while nothing is playing
	Timezone string
}

// Status is what the admin page shows.
type Status struct {
	Enabled bool `json:"enabled"`
	// Open: background work may run now.
	Open     bool   `json:"open"`
	InWindow bool   `json:"inWindow"`
	WhenIdle bool   `json:"whenIdle"`
	Start    string `json:"start"`
	End      string `json:"end"`
	Timezone string `json:"timezone"`
	// NextStart is when the next quiet hours begin (unix seconds), or 0
	// while they're on or the setting is off.
	NextStart int64 `json:"nextStart"`
}

// Gate is shared by the background workers. A nil Gate is always open.
type Gate struct {
	// Overloaded reports that work using path should wait because its drive
	// or the server is overloaded; "" asks about the server alone. It is
	// independent of the configured hours.
	Overloaded func(path string) bool
	Settings   func() Settings
	Busy       func() bool // something is playing
	now        func() time.Time
}

// Constrained reports whether work that uses path should wait for the load to
// drop ("": any work). It is checked between jobs. A CPU-heavy job must not
// repeatedly cancel itself and restart from the beginning.
func (g *Gate) Constrained(path string) bool {
	return g != nil && g.Overloaded != nil && g.Overloaded(path)
}

func (g *Gate) Status() Status {
	if g == nil || g.Settings == nil {
		return Status{Open: true}
	}
	s := g.Settings()
	now := time.Now()
	if g.now != nil {
		now = g.now()
	}
	st := Status{Enabled: s.Enabled, WhenIdle: s.WhenIdle, Start: s.Start, End: s.End, Timezone: s.Timezone}
	if !s.Enabled {
		st.Open = true
		return st
	}
	in, next := Window(s, now)
	st.InWindow = in
	if !in {
		st.NextStart = next.Unix()
	}
	st.Open = in || s.WhenIdle && (g.Busy == nil || !g.Busy())
	return st
}

// Open reports whether background work may run now.
func (g *Gate) Open() bool { return g.Status().Open }

// Window reports whether t falls inside the quiet hours and, if not, when
// they next start. Unreadable times count as always inside, so a broken
// setting never stops background work for good.
func Window(s Settings, t time.Time) (in bool, next time.Time) {
	start, ok1 := ParseClock(s.Start)
	end, ok2 := ParseClock(s.End)
	if !ok1 || !ok2 || start == end {
		return true, time.Time{}
	}
	t = t.In(Location(s.Timezone))
	m := t.Hour()*60 + t.Minute()
	if start < end {
		in = m >= start && m < end
	} else {
		in = m >= start || m < end
	}
	if in {
		return true, time.Time{}
	}
	next = time.Date(t.Year(), t.Month(), t.Day(), start/60, start%60, 0, 0, t.Location())
	if !next.After(t) {
		next = time.Date(t.Year(), t.Month(), t.Day()+1, start/60, start%60, 0, 0, t.Location())
	}
	return false, next
}

// ParseClock reads "HH:MM" (24-hour) as minutes after midnight.
func ParseClock(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h > 23 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

// Location is the named time zone, or the server's own when the name is
// empty or unknown.
func Location(name string) *time.Location {
	if name == "" {
		return time.Local
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.Local
}

// ValidZone reports whether name is empty or a time zone this server knows.
func ValidZone(name string) bool {
	if name == "" {
		return true
	}
	_, err := time.LoadLocation(name)
	return err == nil
}
