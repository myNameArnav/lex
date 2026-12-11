package quiet

import (
	"testing"
	"time"
)

func at(hhmm string) time.Time {
	m, _ := ParseClock(hhmm)
	return time.Date(2026, 3, 10, m/60, m%60, 0, 0, time.UTC)
}

func TestWindow(t *testing.T) {
	cases := []struct {
		start, end, now string
		in              bool
		next            string // when not in; "+" prefix = next day
	}{
		{"01:00", "07:00", "00:59", false, "01:00"},
		{"01:00", "07:00", "01:00", true, ""},
		{"01:00", "07:00", "06:59", true, ""},
		{"01:00", "07:00", "07:00", false, "+01:00"},
		{"23:00", "06:00", "23:30", true, ""},
		{"23:00", "06:00", "03:00", true, ""},
		{"23:00", "06:00", "06:00", false, "23:00"},
		{"23:00", "06:00", "12:00", false, "23:00"},
		{"02:00", "02:00", "12:00", true, ""}, // equal: all day
		{"bad", "06:00", "12:00", true, ""},   // unreadable: never blocks
	}
	for _, c := range cases {
		s := Settings{Enabled: true, Start: c.start, End: c.end, Timezone: "UTC"}
		in, next := Window(s, at(c.now))
		if in != c.in {
			t.Errorf("%s–%s at %s: in=%v, want %v", c.start, c.end, c.now, in, c.in)
			continue
		}
		if c.in {
			continue
		}
		want := at(c.next)
		if c.next[0] == '+' {
			want = at(c.next[1:]).AddDate(0, 0, 1)
		}
		if !next.Equal(want) {
			t.Errorf("%s–%s at %s: next=%v, want %v", c.start, c.end, c.now, next, want)
		}
	}
}

func TestWindowTimezone(t *testing.T) {
	// 20:00 UTC is 01:30 in Kolkata (UTC+5:30): inside 01:00–07:00 there.
	s := Settings{Enabled: true, Start: "01:00", End: "07:00", Timezone: "Asia/Kolkata"}
	if in, _ := Window(s, at("20:00")); !in {
		t.Fatal("20:00 UTC should be inside 01:00–07:00 Asia/Kolkata")
	}
	if in, _ := Window(s, at("02:00")); in {
		t.Fatal("02:00 UTC (07:30 Kolkata) should be outside")
	}
}

func TestGateOpen(t *testing.T) {
	busy := false
	s := Settings{Enabled: true, Start: "01:00", End: "07:00", Timezone: "UTC"}
	now := at("12:00")
	g := &Gate{Settings: func() Settings { return s }, Busy: func() bool { return busy }, now: func() time.Time { return now }}
	if g.Open() {
		t.Error("outside quiet hours, no idle option: should be closed")
	}
	if st := g.Status(); st.NextStart != at("01:00").AddDate(0, 0, 1).Unix() {
		t.Errorf("nextStart = %v", time.Unix(st.NextStart, 0).UTC())
	}
	s.WhenIdle = true
	if !g.Open() {
		t.Error("idle option, nothing playing: should be open")
	}
	busy = true
	if g.Open() {
		t.Error("idle option, something playing: should be closed")
	}
	now = at("02:00")
	if !g.Open() {
		t.Error("inside quiet hours: should be open even while playing")
	}
	s.Enabled = false
	now = at("12:00")
	if !g.Open() {
		t.Error("quiet hours off: always open")
	}
	var nilGate *Gate
	if !nilGate.Open() {
		t.Error("nil gate: always open")
	}
}

func TestParseClock(t *testing.T) {
	for s, want := range map[string]int{"00:00": 0, "01:30": 90, "23:59": 1439} {
		if m, ok := ParseClock(s); !ok || m != want {
			t.Errorf("%q = %d,%v", s, m, ok)
		}
	}
	for _, s := range []string{"", "1:30", "24:00", "12:60", "ab:cd", "12-30"} {
		if _, ok := ParseClock(s); ok {
			t.Errorf("%q should not parse", s)
		}
	}
}
