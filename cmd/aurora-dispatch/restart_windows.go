package main

import (
	"errors"
	"os"
	"os/exec"
)

// restartCode is the exit code a server uses to ask the process that started
// it for the installed version.
const restartCode = 75

// runInstalled runs the binary until it ends. Windows cannot replace a
// process, so this one stays as its parent and passes the streams on. A server
// that already has such a parent asks it instead, so they never pile up.
func runInstalled(executable string) error {
	if os.Getenv(restartedEnv) != "" {
		os.Exit(restartCode)
	}
	for {
		cmd := exec.Command(executable, os.Args[1:]...)
		cmd.Env = append(os.Environ(), restartedEnv+"=1")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != restartCode {
			return err
		}
	}
}
