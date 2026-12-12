//go:build linux

package proc

import (
	"os/exec"
	"runtime"
	"syscall"
)

// I/O priority (ioprio_set(2)): the idle class only gets the disk when no
// one else wants it, so a background read never delays playback's reads.
// The kernel's I/O scheduler has to honour it: BFQ does fully, mq-deadline
// only partly.
const (
	ioprioWhoProcess = 1 // who is a thread id; 0 is the calling thread
	ioprioClassShift = 13
	ioprioClassIdle  = 3
	ioprioIdle       = ioprioClassIdle << ioprioClassShift
)

func ioprioGet() (int, error) {
	r, _, errno := syscall.Syscall(syscall.SYS_IOPRIO_GET, ioprioWhoProcess, 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(r), nil
}

func ioprioSet(prio int) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOPRIO_SET, ioprioWhoProcess, 0, uintptr(prio)); errno != 0 {
		return errno
	}
	return nil
}

// startLow starts cmd from a thread of its own that first drops to nice 19
// and idle I/O, so the child inherits both from the start. Setting them on
// the child's pid afterwards would only reach its main thread (Linux keeps
// both per thread), and ffmpeg reads and decodes on threads it starts
// right away. The thread stays locked to its goroutine, so it ends with it
// and its lowered priority never runs anything else.
func startLow(cmd *exec.Cmd) error {
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19) // 0: this thread
		_ = ioprioSet(ioprioIdle)
		errc <- cmd.Start()
	}()
	return <-errc
}

// ioThread pins the calling goroutine to its thread so the I/O class of
// its reads can be switched (ioprio is per thread on Linux).
type ioThread struct {
	old    int
	usable bool
	idle   bool
	stuck  bool // couldn't restore: the thread must never run anything else
}

func pinIO() *ioThread {
	runtime.LockOSThread()
	old, err := ioprioGet()
	return &ioThread{old: old, usable: err == nil}
}

func (t *ioThread) setIdle(idle bool) {
	if !t.usable || t.stuck || idle == t.idle {
		return
	}
	prio := t.old
	if idle {
		prio = ioprioIdle
	}
	if err := ioprioSet(prio); err != nil {
		t.stuck = t.idle
		return
	}
	t.idle = idle
}

// release restores the thread's I/O class and unpins it. If that fails the
// goroutine stays pinned, so the thread ends with it.
func (t *ioThread) release() {
	t.setIdle(false)
	if !t.idle && !t.stuck {
		runtime.UnlockOSThread()
	}
}
