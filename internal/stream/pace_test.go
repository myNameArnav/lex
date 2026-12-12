package stream

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPacePolicy(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	started := now.Add(-time.Minute)
	base := paceInput{now: now, jobStart: started, from: 0, beat: now, pos: 100}
	with := func(f func(*paceInput)) paceInput {
		in := base
		f(&in)
		return in
	}
	for _, c := range []struct {
		name string
		in   paceInput
		want paceAction
	}{
		{"just ahead keeps running", with(func(in *paceInput) { in.outTime = 200 }), paceKeep},
		{"far ahead suspends", with(func(in *paceInput) { in.outTime = 221 }), paceSuspend},
		{"suspended between the marks stays", with(func(in *paceInput) { in.outTime = 190; in.suspended = true }), paceKeep},
		{"suspended under 60 s continues", with(func(in *paceInput) { in.outTime = 159; in.suspended = true }), paceContinue},
		// The player moved on since its last heartbeat: 220 - (100 + 15).
		{"position extrapolated between heartbeats", with(func(in *paceInput) {
			in.outTime, in.beat = 221, now.Add(-15*time.Second)
		}), paceKeep},
		{"paused player is not extrapolated", with(func(in *paceInput) {
			in.outTime, in.beat, in.paused = 221, now.Add(-15*time.Second), true
		}), paceSuspend},
		{"faster playback counts", with(func(in *paceInput) {
			in.outTime, in.beat, in.rate, in.suspended = 175, now.Add(-10*time.Second), 2, true
		}), paceContinue},
		// No heartbeat yet: playing from the job's start, a minute ago.
		{"no heartbeat yet, within reach", with(func(in *paceInput) { in.outTime, in.beat = 170, time.Time{} }), paceKeep},
		{"no heartbeat yet, a fast reader", with(func(in *paceInput) { in.outTime, in.beat = 500, time.Time{} }), paceSuspend},
		{"heartbeat from before a seek is ignored", with(func(in *paceInput) {
			in.from, in.outTime, in.beat, in.pos = 1000, 1130, started.Add(-time.Second), 100
		}), paceKeep},
		{"heartbeat from before a seek, fast reader", with(func(in *paceInput) {
			in.from, in.outTime, in.beat, in.pos = 1000, 1300, started.Add(-time.Second), 100
		}), paceSuspend},
		{"heartbeat behind a forward seek runs", with(func(in *paceInput) {
			in.from, in.outTime = 1000, 1130
		}), paceKeep},
		{"stale heartbeats continue a suspended job", with(func(in *paceInput) {
			in.jobStart = now.Add(-10 * time.Minute)
			in.outTime, in.beat, in.suspended, in.paused = 500, now.Add(-2*time.Minute), true, true
		}), paceContinue},
		{"buffering player continues a suspended job", with(func(in *paceInput) {
			in.outTime, in.suspended, in.buffering = 500, true, true
		}), paceContinue},
		{"backward seek keeps running", with(func(in *paceInput) { in.from, in.outTime = 10, 40 }), paceKeep},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := pace(c.in); got != c.want {
				ahead, known := paceAheadOf(c.in)
				t.Fatalf("got %v, want %v (ahead %.0f known %v)", got, c.want, ahead, known)
			}
		})
	}
}

// procState is the process's ps state letter ("T" = stopped), "" if gone.
func procState(pid int) string {
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return strings.TrimSpace(string(out))
}

// A suspended job really stops, and Stop ends it anyway: no stopped ffmpeg
// is left behind after a seek, a closed player or an expired session.
func TestSuspendedJobStops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGSTOP")
	}
	j, err := StartJob("sleep", Command{Args: []string{"30"}}, Params{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	pid := j.Pid()
	if !j.Suspend() || !j.Suspended() || !j.Progress().Suspended {
		t.Fatal("not suspended")
	}
	if st := procState(pid); !strings.HasPrefix(st, "T") {
		t.Fatalf("process state %q, want stopped", st)
	}
	j.Resume()
	if st := procState(pid); strings.HasPrefix(st, "T") || j.Suspended() {
		t.Fatalf("process state %q after resume", st)
	}
	j.Suspend()
	j.Stop()
	select {
	case <-j.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("suspended job did not exit on Stop")
	}
	if j.Suspend() {
		t.Fatal("a stopped job was suspended again")
	}
}

// The manager's tick suspends a session's job that is far ahead of the
// player's heartbeat position, and continues it once playback catches up.
func TestManagerPacesStreamJobs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGSTOP")
	}
	m := &Manager{m: map[string]*Session{}}
	s, err := m.Open(&Session{ID: "s", UserID: 1, ItemID: 1, FileID: 1, Extra: true})
	if err != nil {
		t.Fatal(err)
	}
	j, err := m.AttachJob(s, 1, false, func() (*Job, error) {
		return StartJob("sleep", Command{Args: []string{"30"}}, Params{VideoCopy: true}, 0)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer j.Stop()
	setOut := func(sec float64) {
		j.mu.Lock()
		j.prog.OutTime = sec
		j.mu.Unlock()
	}
	tick := func() {
		m.mu.Lock()
		m.paceJobsLocked(time.Now())
		m.mu.Unlock()
	}
	setOut(60)
	tick()
	if j.Suspended() {
		t.Fatal("suspended 60 s ahead of a player that just started")
	}
	// A reader far ahead of the player before its first heartbeat.
	setOut(300)
	m.Pace(s)
	if !j.Suspended() {
		t.Fatal("300 s ahead before the first heartbeat but not suspended")
	}
	if _, err := m.Heartbeat("s", 1, 280, false, ClientStats{}); err != nil {
		t.Fatal(err)
	}
	tick()
	if j.Suspended() {
		t.Fatal("20 s ahead but still suspended")
	}
	if _, err := m.Heartbeat("s", 1, 100, true, ClientStats{}); err != nil {
		t.Fatal(err)
	}
	tick()
	if !j.Suspended() {
		t.Fatal("200 s ahead of a paused player but not suspended")
	}
	m.Heartbeat("s", 1, 250, false, ClientStats{})
	tick()
	if j.Suspended() {
		t.Fatal("50 s ahead but still suspended")
	}
	m.Heartbeat("s", 1, 100, true, ClientStats{})
	tick()
	m.Stop("s", 1)
	select {
	case <-j.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("suspended job outlived its session")
	}
}
