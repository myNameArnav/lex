//go:build !linux

package proc

import "os/exec"

// Only Linux has per-process I/O priorities; elsewhere background jobs just
// run at the lowest CPU priority.

func startLow(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	Nice(cmd.Process.Pid, 19)
	return nil
}

type ioThread struct{}

func pinIO() *ioThread { return &ioThread{} }

func (t *ioThread) setIdle(bool) {}

func (t *ioThread) release() {}
