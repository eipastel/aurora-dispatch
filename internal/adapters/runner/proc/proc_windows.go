//go:build windows

package proc

import (
	"os/exec"
	"strconv"
)

// killTree stops the worker and every process it started. On Windows the
// opencode launcher spawns children that keep the output pipe open, so
// killing only the launcher leaves the task running and the stop hanging.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	if err := kill.Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}

// Configure makes cancellation stop the whole process tree and bounds
// how long Wait blocks on inherited pipes.
func Configure(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = WaitDelay
}
