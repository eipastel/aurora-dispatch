// Package codex registers aurora-dispatch with Codex through its own command
// line. It never touches Codex's files, which also hold logins.
package codex

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/agentcli"
)

// server is the name the MCP server is registered under.
const server = "aurora-dispatch"

// Installer implements core.Installer for Codex.
type Installer struct {
	cli agentcli.CLI
}

// New builds the installer.
func New(run agentcli.Run, lookPath agentcli.LookPath) *Installer {
	return &Installer{cli: agentcli.CLI{Program: "codex", Run: run, LookPath: lookPath}}
}

// Name is the agent's name.
func (i *Installer) Name() string { return "codex" }

// Detected reports whether codex is on PATH.
func (i *Installer) Detected() bool { return i.cli.Found() }

// Registered reads the registered command. The parse error leaves the output
// out because it may hold environment values.
func (i *Installer) Registered(ctx context.Context) (string, bool, error) {
	out, err := i.cli.Call(ctx, "mcp", "get", server, "--json")
	if agentcli.Exited(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var entry struct {
		Transport struct {
			Command string `json:"command"`
		} `json:"transport"`
	}
	if err := json.Unmarshal(out, &entry); err != nil {
		return "", false, errors.New("codex mcp get: unreadable JSON output")
	}
	return entry.Transport.Command, true, nil
}

// Install adds the server; codex overwrites an existing one.
func (i *Installer) Install(ctx context.Context, command string) error {
	return i.cli.Change(ctx, "mcp", "add", server, "--", command)
}

// Uninstall removes the server when registered.
func (i *Installer) Uninstall(ctx context.Context) error {
	_, ok, err := i.Registered(ctx)
	if err != nil || !ok {
		return err
	}
	return i.cli.Change(ctx, "mcp", "remove", server)
}
