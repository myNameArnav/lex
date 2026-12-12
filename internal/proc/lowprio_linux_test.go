//go:build linux

package proc

import (
	"os/exec"
	"syscall"
	"testing"
)

// A background child starts at nice 19 and idle I/O, and the caller's own
// priorities are untouched.
func TestStartBackgroundPriority(t *testing.T) {
	before, err := ioprioGet()
	if err != nil {
		t.Skipf("ioprio_get: %v", err)
	}
	cmd := exec.Command("sleep", "5")
	if err := StartBackground(cmd); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	pid := cmd.Process.Pid
	r, _, errno := syscall.Syscall(syscall.SYS_IOPRIO_GET, ioprioWhoProcess, uintptr(pid), 0)
	if errno != 0 {
		t.Fatalf("ioprio_get child: %v", errno)
	}
	if int(r)>>ioprioClassShift != ioprioClassIdle {
		t.Errorf("child I/O priority %#x, want idle class", r)
	}
	// getpriority returns 20-nice on Linux.
	if p, err := syscall.Getpriority(syscall.PRIO_PROCESS, pid); err != nil || 20-p != 19 {
		t.Errorf("child nice = %d (%v), want 19", 20-p, err)
	}
	if after, _ := ioprioGet(); after != before {
		t.Errorf("caller's I/O priority changed: %#x -> %#x", before, after)
	}
}

func TestIOThreadRestores(t *testing.T) {
	before, err := ioprioGet()
	if err != nil {
		t.Skipf("ioprio_get: %v", err)
	}
	io := PinIO()
	io.SetIdle(true)
	if p, _ := ioprioGet(); p>>ioprioClassShift != ioprioClassIdle {
		t.Errorf("idle: %#x, want idle class", p)
	}
	io.SetIdle(false)
	if p, _ := ioprioGet(); p != before {
		t.Errorf("back: %#x, want %#x", p, before)
	}
	io.SetIdle(true)
	io.Release()
	// Still on the same thread here only by chance; either way it must not
	// be idle.
	if p, _ := ioprioGet(); p>>ioprioClassShift == ioprioClassIdle {
		t.Errorf("idle I/O priority leaked: %#x", p)
	}
}
