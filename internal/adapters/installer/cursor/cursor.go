// Package cursor registers aurora-dispatch with Cursor, which has no command
// for it, by editing ~/.cursor/mcp.json.
package cursor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/jsonedit"
)

// server is the name the MCP server is registered under.
const server = "aurora-dispatch"

// registration is the entry written under mcpServers.
type registration struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// Installer implements core.Installer for Cursor.
type Installer struct {
	dir string
}

// New builds the installer for the user's home directory.
func New(home string) *Installer {
	return &Installer{dir: filepath.Join(home, ".cursor")}
}

// Name is the agent's name.
func (i *Installer) Name() string { return "cursor" }

// Detected reports whether the Cursor directory exists.
func (i *Installer) Detected() bool {
	info, err := os.Stat(i.dir)
	return err == nil && info.IsDir()
}

// Registered reads the registered command.
func (i *Installer) Registered(context.Context) (string, bool, error) {
	raw, ok, err := i.entry().Get()
	if err != nil || !ok {
		return "", false, err
	}
	var value registration
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false, fmt.Errorf("%s: unreadable %s entry: %w", i.entry().File, server, err)
	}
	return value.Command, true, nil
}

// Install writes the entry, replacing an older one.
func (i *Installer) Install(_ context.Context, command string) error {
	value := registration{Command: command, Args: []string{}}
	text, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode registration: %w", err)
	}
	return i.entry().Set(value, fmt.Sprintf(`add "%s": %s under "mcpServers" by hand`, server, text))
}

// Uninstall removes the entry.
func (i *Installer) Uninstall(context.Context) error {
	return i.entry().Delete(`remove "` + server + `" from "mcpServers" by hand`)
}

// entry locates the registration.
func (i *Installer) entry() jsonedit.Entry {
	return jsonedit.Entry{File: filepath.Join(i.dir, "mcp.json"), Path: []string{"mcpServers", server}}
}
