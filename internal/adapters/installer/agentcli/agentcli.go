// Package agentcli runs the command line of an AI agent, so that each agent
// keeps writing its configuration in its own format.
package agentcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Timeout bounds every call of an agent's command line.
const Timeout = 30 * time.Second

// Run executes a program and returns its output.
type Run func(ctx context.Context, name string, args ...string) ([]byte, error)

// LookPath resolves a program name, like exec.LookPath.
type LookPath func(name string) (string, error)

// CLI is the command line of one agent.
type CLI struct {
	// Program is the executable name looked up on PATH.
	Program string
	// Run executes it.
	Run Run
	// LookPath finds it.
	LookPath LookPath
}

// Found reports whether the program is on PATH.
func (c CLI) Found() bool {
	_, err := c.LookPath(c.Program)
	return err == nil
}

// Call runs the program with a timeout. The resolved path is executed, which
// makes Windows .cmd shims work.
func (c CLI) Call(ctx context.Context, args ...string) ([]byte, error) {
	path, err := c.LookPath(c.Program)
	if err != nil {
		return nil, fmt.Errorf("find %s: %w", c.Program, err)
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	out, err := c.Run(ctx, path, args...)
	if ctx.Err() != nil {
		return out, fmt.Errorf("%s did not finish: %w", c.Program, ctx.Err())
	}
	return out, err
}

// Change runs a command that modifies the agent's configuration and puts the
// program's output in the error. Never use it for commands that print the
// configuration, which may hold secrets.
func (c CLI) Change(ctx context.Context, args ...string) error {
	out, err := c.Call(ctx, args...)
	if err == nil {
		return nil
	}
	if text := strings.TrimSpace(string(out)); text != "" {
		return fmt.Errorf("%s %s: %w: %s", c.Program, args[1], err, text)
	}
	return fmt.Errorf("%s %s: %w", c.Program, args[1], err)
}

// Exited reports whether err means that the program ran and ended with a
// non-zero exit code, as opposed to not running or not finishing.
func Exited(err error) bool {
	var exit interface{ ExitCode() int }
	return errors.As(err, &exit) &&
		!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)
}

// Exec is the real Run. It returns standard output alone on success, so
// warnings do not corrupt it, and both streams on failure.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// A shim's children can keep the pipes open after it is killed.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return append(stdout.Bytes(), stderr.Bytes()...), err
	}
	return stdout.Bytes(), nil
}
