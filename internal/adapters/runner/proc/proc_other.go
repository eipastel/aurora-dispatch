//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// killTree stops the worker and every process in its group.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}

// Configure makes cancellation stop the whole process group and bounds
// how long Wait blocks on inherited pipes.
func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = WaitDelay
}

// family is every process of a worker's group, which outlives the worker.
type family struct{ group int }

func follow(cmd *exec.Cmd) family { return family{group: cmd.Process.Pid} }

func (f family) kill() { _ = syscall.Kill(-f.group, syscall.SIGKILL) }

func (f family) close() {}
