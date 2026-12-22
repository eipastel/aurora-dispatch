// Package claudecode registers aurora-dispatch with Claude Code through its
// own command line, in the user scope.
package claudecode

import (
	"context"
	"errors"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/agentcli"
)

// server is the name the MCP server is registered under.
const server = "aurora-dispatch"

// Installer implements core.Installer for Claude Code.
type Installer struct {
	cli agentcli.CLI
}

// New builds the installer.
func New(run agentcli.Run, lookPath agentcli.LookPath) *Installer {
	return &Installer{cli: agentcli.CLI{Program: "claude", Run: run, LookPath: lookPath}}
}

// Name is the agent's name.
func (i *Installer) Name() string { return "claude-code" }

// Detected reports whether claude is on PATH.
func (i *Installer) Detected() bool { return i.cli.Found() }

// Registered reads the user-scope registration. The raw output may hold
// environment values, so only the scope and command lines are read.
func (i *Installer) Registered(ctx context.Context) (string, bool, error) {
	out, err := i.cli.Call(ctx, "mcp", "get", server)
	if agentcli.Exited(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	command := ""
	for _, line := range strings.Split(string(out), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		switch key {
		case "Scope":
			if !strings.HasPrefix(value, "User") {
				return "", false, nil
			}
		case "Command":
			command = value
		}
	}
	return command, true, nil
}

// Install adds the server, removing an older registration first because
// claude refuses to overwrite one.
func (i *Installer) Install(ctx context.Context, command string) error {
	old, ok, err := i.Registered(ctx)
	if err == nil && ok && old == command {
		return nil
	}
	var removeErr error
	if ok || err != nil {
		removeErr = i.remove(ctx)
	}
	if err := i.cli.Change(ctx, "mcp", "add", server, "-s", "user", "--", command); err != nil {
		return errors.Join(removeErr, err)
	}
	return nil
}

// Uninstall removes the server when registered.
func (i *Installer) Uninstall(ctx context.Context) error {
	_, ok, err := i.Registered(ctx)
	if err != nil || !ok {
		return err
	}
	return i.remove(ctx)
}

// remove deletes the user-scope registration.
func (i *Installer) remove(ctx context.Context) error {
	return i.cli.Change(ctx, "mcp", "remove", server, "-s", "user")
}
