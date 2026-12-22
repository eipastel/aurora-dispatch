package core

import "context"

// Installer registers the aurora-dispatch MCP server (stdio, no arguments)
// with one AI agent. Adapters implement it per agent; only the explicit
// install, uninstall and doctor commands use it, never the server.
type Installer interface {
	// Name is the agent this installer integrates with.
	Name() string
	// Detected reports whether the agent exists on this machine.
	Detected() bool
	// Registered returns the registered command, false when the agent has no
	// registration of aurora-dispatch.
	Registered(ctx context.Context) (command string, ok bool, err error)
	// Install registers command, replacing an older registration. It is
	// idempotent.
	Install(ctx context.Context, command string) error
	// Uninstall removes the registration. An absent one is not an error.
	Uninstall(ctx context.Context) error
}
