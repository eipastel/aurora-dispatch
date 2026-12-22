// Package opencode registers aurora-dispatch with opencode. It adds through
// opencode's command line and, as opencode has no remove command, reads and
// removes by editing its global configuration.
package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/agentcli"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/jsonedit"
)

// server is the name the MCP server is registered under.
const server = "aurora-dispatch"

// files are the names the global configuration may have.
var files = []string{"opencode.jsonc", "opencode.json"}

// Installer implements core.Installer for opencode.
type Installer struct {
	cli       agentcli.CLI
	configDir string
}

// New builds the installer; configDir is opencode's global configuration
// directory, see ConfigDir.
func New(run agentcli.Run, lookPath agentcli.LookPath, configDir string) *Installer {
	return &Installer{
		cli:       agentcli.CLI{Program: "opencode", Run: run, LookPath: lookPath},
		configDir: configDir,
	}
}

// ConfigDir is opencode's global configuration directory: under
// XDG_CONFIG_HOME when set, else ~/.config, on every system.
func ConfigDir(home, xdgConfigHome string) string {
	if xdgConfigHome == "" {
		xdgConfigHome = filepath.Join(home, ".config")
	}
	return filepath.Join(xdgConfigHome, "opencode")
}

// Name is the agent's name.
func (i *Installer) Name() string { return "opencode" }

// Detected reports whether opencode is on PATH.
func (i *Installer) Detected() bool { return i.cli.Found() }

// Registered reads the command from the global configuration.
func (i *Installer) Registered(context.Context) (string, bool, error) {
	for _, entry := range i.entries() {
		raw, ok, err := entry.Get()
		if err != nil {
			return "", false, err
		}
		if !ok {
			continue
		}
		var value struct {
			Command []string `json:"command"`
		}
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", false, fmt.Errorf("%s: unreadable %s entry: %w", entry.File, server, err)
		}
		if len(value.Command) == 0 {
			return "", true, nil
		}
		return value.Command[0], true, nil
	}
	return "", false, nil
}

// Install adds the server; opencode overwrites an existing one and keeps the
// file's comments.
func (i *Installer) Install(ctx context.Context, command string) error {
	return i.cli.Change(ctx, "mcp", "add", "--global", server, "--", command)
}

// Uninstall removes the entry from every configuration file that has it.
func (i *Installer) Uninstall(context.Context) error {
	var errs []error
	for _, entry := range i.entries() {
		errs = append(errs, entry.Delete(`remove "`+server+`" from "mcp" > "servers" by hand`))
	}
	return errors.Join(errs...)
}

// entries locates the registration in each configuration file.
func (i *Installer) entries() []jsonedit.Entry {
	entries := make([]jsonedit.Entry, 0, len(files))
	for _, name := range files {
		entries = append(entries, jsonedit.Entry{
			File: filepath.Join(i.configDir, name),
			Path: []string{"mcp", "servers", server},
		})
	}
	return entries
}
