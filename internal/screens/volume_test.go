package screens_test

import (
	"testing"
	"time"

	"lex/internal/screens"
	"lex/internal/screens/screenstest"
)

func TestVolume(t *testing.T) {
	each(t, func(t *testing.T, kind string, tv *screenstest.TV) {
		c, _ := dial(t, kind, tv)
		c.Busy()
		// Only a v3 player does not say how loud it is before anything changes it.
		if v := c.Volume(); v == nil || v.Known != (kind != screens.FCast) || (v.Known && v.Level != 0.5) {
			t.Fatalf("at first %+v", v)
		}
		is := func(what string, level float64, muted bool) {
			t.Helper()
			var v *screens.Volume
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				if v = c.Volume(); v != nil && *v == (screens.Volume{Level: level, Muted: muted, Known: true}) {
					return
				}
			}
			t.Fatalf("%s: %+v, want %v %v", what, v, level, muted)
		}
		set := func(level float64, muted bool) {
			t.Helper()
			if err := c.SetVolume(level, muted); err != nil {
				t.Fatal(err)
			}
		}
		set(0.3, false)
		is("set", 0.3, false)
		set(0.3, true)
		is("muted", 0.3, true)
		eventually(t, func() bool { l, m := tv.Volume(); return m || l == 0 })
		set(0.3, false)
		is("unmuted", 0.3, false)
		eventually(t, func() bool { l, m := tv.Volume(); return !m && l == 0.3 })
		tv.Turn(0.8, false)
		is("turned up on the TV", 0.8, false)
		if kind != screens.Cast {
			tv.Turn(0, false)
			is("silenced on the TV", 0.8, true)
		}
		set(7, false)
		is("too loud", 1, false)
	})
}

func TestFixedVolume(t *testing.T) {
	tv := screenstest.NewCast(t)
	tv.FixedVolume = true
	c, _ := dial(t, screens.Cast, tv)
	c.Busy()
	if v := c.Volume(); v != nil {
		t.Errorf("volume = %+v", v)
	}
	if c.SetVolume(0.5, false) == nil {
		t.Error("a fixed volume was set")
	}
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never happened")
		}
	}
}
