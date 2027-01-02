//go:build !windows

package main

import (
	"os"
	"syscall"
)

// runInstalled replaces this process with the binary.
func runInstalled(executable string) error {
	return syscall.Exec(executable, os.Args, append(os.Environ(), restartedEnv+"=1"))
}
