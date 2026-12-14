package stream

import (
	"slices"
	"testing"
)

// A session's own slots don't make it wait: a seek or a new plan replaces
// its job. Other sessions' and Live TV's do, up to the limit; 0 is no limit.
func TestTranscodesBusy(t *testing.T) {
	var tr Transcodes
	if tr.Busy("a", 1) {
		t.Fatal("busy with no slots held")
	}
	tr.Acquire("mse:a:1", 1)
	if tr.Busy("a", 1) {
		t.Fatal("a waits for its own slot")
	}
	if !tr.Busy("b", 1) || !tr.Busy("", 1) {
		t.Fatal("b doesn't wait for a's slot")
	}
	if tr.Busy("b", 2) || tr.Busy("b", 0) {
		t.Fatal("waits below the limit, or with no limit")
	}
	tr.Acquire("live-x1y2z3", 2)
	if !tr.Busy("b", 2) || tr.Busy("a", 2) {
		t.Fatal("a Live TV channel's slot doesn't count, or a's own does")
	}
	if got := tr.Owners(); !slices.Equal(got, []string{"live-x1y2z3", "mse:a:1"}) {
		t.Fatalf("owners = %v", got)
	}
}

func TestSlotSession(t *testing.T) {
	for owner, want := range map[string]string{
		"mse:abc:3":           "abc",
		"hls:live-abc:12":     "live-abc",
		"live-x1y2z3":         "",
		"mse:":                "",
		"something:else:else": "",
	} {
		if got := SlotSession(owner); got != want {
			t.Errorf("SlotSession(%q) = %q, want %q", owner, got, want)
		}
	}
}
