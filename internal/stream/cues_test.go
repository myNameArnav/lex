package stream

import "testing"

func TestParseVTT(t *testing.T) {
	cues := ParseVTT([]byte("WEBVTT\n\nNOTE x\n\n1\n00:00:01.500 --> 00:00:03.000 align:start\n<i>Don't</i> you\n{\\an8}forget about me\n\n00:01.000 --> 00:02.000\nDon't you forget about me\n\n01:02:03,250 --> 01:02:04,000\nTom &amp; Jerry\n"))
	if len(cues) != 2 {
		t.Fatalf("cues = %+v, want 2 (the repeat dropped)", cues)
	}
	if c := cues[0]; c.Start != 1.5 || c.End != 3 || c.Text != "Don't you forget about me" {
		t.Fatalf("first cue = %+v", c)
	}
	if c := cues[1]; c.Start != 3723.25 || c.Text != "Tom & Jerry" {
		t.Fatalf("last cue = %+v", c)
	}
}

func TestMatcher(t *testing.T) {
	for _, tc := range []struct {
		q, text string
		a, b    int
		ok      bool
	}{
		{"dont you", "Well... Don't — you forget", 8, 19, true},
		{"FORGET", "Don't you forget", 10, 16, true},
		{"café", "Le Café, s'il vous plaît", 3, 7, true},
		{"spider man", "Spider-Man!", 0, 10, true},
		{"nope", "Don't you forget", 0, 0, false},
	} {
		m := NewMatcher(tc.q)
		a, b, ok := m.Find(tc.text)
		if ok != tc.ok || a != tc.a || b != tc.b {
			t.Errorf("Find(%q in %q) = %d,%d,%v want %d,%d,%v", tc.q, tc.text, a, b, ok, tc.a, tc.b, tc.ok)
		}
	}
	if NewMatcher(" ?! ") != nil {
		t.Error("punctuation-only query should be empty")
	}
}
