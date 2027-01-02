package mcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// WithSharedProcess says that one process serves every agent session, so an
// update needs that process restarted instead of a new session.
func WithSharedProcess() Option {
	return func(s *Server) { s.shared = true }
}

// HTTPHandler serves MCP over streamable HTTP to many agent sessions. Each
// session gets its own server from newServer, so wait_tasks without ids keeps
// waiting only for the tasks of that session. Requests a web page makes from
// another origin are refused.
func HTTPHandler(newServer func() *Server) http.Handler {
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return newServer().srv }, nil)
	return http.NewCrossOriginProtection().Handler(handler)
}
