package mcp

import (
	"context"
	"fmt"
)

// InstalledVersion tells whether another version of the server was installed
// since this one started.
type InstalledVersion interface {
	// Replacement returns the installed version when it is not the running
	// one, else "".
	Replacement(ctx context.Context) string
}

// WithInstalledVersion makes submit_task, wait_tasks and setup_status say when the
// session runs an outdated server.
func WithInstalledVersion(v InstalledVersion) Option {
	return func(s *Server) { s.installed = v }
}

// updateNotice tells the agent that its session runs an outdated server, or
// returns "".
func (s *Server) updateNotice(ctx context.Context) string {
	if s.installed == nil {
		return ""
	}
	version := s.installed.Replacement(ctx)
	if version == "" {
		return ""
	}
	if s.shared {
		return fmt.Sprintf("aurora-dispatch %s is installed, but the shared server still runs %s. "+
			"Tell the user to restart it once the tasks of every session are finished: restarting interrupts them.",
			version, s.version)
	}
	return fmt.Sprintf("aurora-dispatch %s is installed, but this session still runs %s. "+
		"Tell the user to open a new session to use it, after the tasks of this one are finished: closing the session interrupts them.",
		version, s.version)
}
