package proc

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

// diskSlot lets one background job at a time read a media file from start
// to end (trickplay thumbnails, intro fingerprints). On a hard drive two
// such readers make it seek between files, so both take far longer than
// running one after the other, and both compete with playback for longer.
var diskSlot = make(chan struct{}, 1)

// AcquireDisk waits for the background disk slot. Call release when the
// read is done.
func AcquireDisk(ctx context.Context) (release func(), err error) {
	select {
	case diskSlot <- struct{}{}:
		return func() { <-diskSlot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// StartBackground starts cmd at the lowest CPU priority (nice 19) and, on
// Linux, the idle I/O class, so a background job (trickplay, intro
// fingerprints, subtitle indexing) only reads the disk when playback
// doesn't.
func StartBackground(cmd *exec.Cmd) error { return startLow(cmd) }

// IOThread lets an in-process background job (the SSD cache copy) put its
// own disk reads in the idle I/O class, and take them out again when they
// become urgent. It pins the calling goroutine to its OS thread (ioprio
// is per thread on Linux; elsewhere it does nothing): use it from one
// goroutine, which must do the reads itself, and Release it when done.
type IOThread struct{ t *ioThread }

// PinIO starts an IOThread on the calling goroutine.
func PinIO() IOThread { return IOThread{pinIO()} }

// SetIdle switches the goroutine's reads to the idle I/O class or back.
func (t IOThread) SetIdle(idle bool) { t.t.setIdle(idle) }

// Release restores the I/O class and unpins the goroutine.
func (t IOThread) Release() { t.t.release() }

// ErrStalled is returned by RunWatched when ffmpeg stopped making progress.
var ErrStalled = errors.New("no progress")

// ErrYielded is returned by RunBackground when the job was stopped because
// yield asked for it.
var ErrYielded = errors.New("stopped for playback")

// ProgressArgs make ffmpeg report progress on file descriptor 3, for
// RunWatched. They go before the inputs.
var ProgressArgs = []string{"-nostats", "-progress", "pipe:3", "-stats_period", "5"}

// YieldEvery is how often background jobs ask whether to make way (tests
// shorten it).
var YieldEvery = 5 * time.Second

// RunWatched starts cmd (an ffmpeg with ProgressArgs) at the lowest
// priority and waits for it, killing it if no progress line arrives for
// stall. A slow disk then only makes the job take longer; a stuck one
// still ends. The command's context sets the hard limit.
func RunWatched(cmd *exec.Cmd, stall time.Duration) error {
	return RunBackground(cmd, stall, nil)
}

// RunYielding starts cmd with StartBackground and waits for it, stopping
// it (ErrYielded) as soon as yield, checked every few seconds, reports that
// it should make way, e.g. for playback reading the same disk.
func RunYielding(cmd *exec.Cmd, yield func() bool) error {
	if err := StartBackground(cmd); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t := time.NewTicker(YieldEvery)
	defer t.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-t.C:
			if yield() {
				cmd.Process.Kill()
				<-done
				return ErrYielded
			}
		}
	}
}

// RunBackground is RunWatched that also stops the job, returning
// ErrYielded, as soon as yield (checked every few seconds) reports that it
// should make way, e.g. for playback reading the same disk.
func RunBackground(cmd *exec.Cmd, stall time.Duration, yield func() bool) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, pw)
	if err := StartBackground(cmd); err != nil {
		pr.Close()
		pw.Close()
		return err
	}
	pw.Close()
	progress := make(chan struct{}, 1)
	go func() {
		defer pr.Close()
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			select {
			case progress <- struct{}{}:
			default:
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t := time.NewTimer(stall)
	defer t.Stop()
	var tick <-chan time.Time
	if yield != nil {
		tk := time.NewTicker(YieldEvery)
		defer tk.Stop()
		tick = tk.C
	}
	for {
		select {
		case err := <-done:
			return err
		case <-progress:
			if !t.Stop() {
				select {
				case <-t.C:
				default:
				}
			}
			t.Reset(stall)
		case <-tick:
			if yield() {
				cmd.Process.Kill()
				<-done
				return ErrYielded
			}
		case <-t.C:
			cmd.Process.Kill()
			<-done
			return ErrStalled
		}
	}
}
