//go:build windows

package proc

import (
	"os/exec"
	"strconv"

	"golang.org/x/sys/windows"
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

// family is every process a worker starts, held together by a job object: a
// process tree cannot be walked once its parents ended.
type family struct{ job windows.Handle }

// follow is best effort: without a job, leftovers are only not stopped.
func follow(cmd *exec.Cmd) family {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return family{}
	}
	assignErr := err
	err = cmd.Process.WithHandle(func(h uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(h))
	})
	if err != nil || assignErr != nil {
		_ = windows.CloseHandle(job)
		return family{}
	}
	return family{job: job}
}

func (f family) kill() {
	if f.job != 0 {
		_ = windows.TerminateJobObject(f.job, 1)
	}
}

func (f family) close() {
	if f.job != 0 {
		_ = windows.CloseHandle(f.job)
	}
}
