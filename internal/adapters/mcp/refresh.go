package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// refreshSetup makes every tool call see the configuration as it is now,
// whichever session changed it (ADR-0026).
func (s *Server) refreshSetup(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" {
			if err := s.setup.Refresh(); err != nil {
				s.logger.Warn("refresh the configuration", "error", err)
			}
		}
		return next(ctx, method, req)
	}
}
