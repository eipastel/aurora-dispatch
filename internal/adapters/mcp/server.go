// Package mcp exposes the aurora-dispatch use cases as MCP tools, mapping the
// contract in docs/mcp-tools.md onto the engine.
package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Server wires the engine into an MCP server.
type Server struct {
	engine *core.Engine
	logger *slog.Logger
	srv    *mcp.Server

	// mine holds the ids this server process submitted, so wait_tasks can
	// wait for "all my pending tasks" without the caller tracking them.
	mu   sync.Mutex
	mine []string
	// reported holds the ids whose final state wait_tasks already delivered.
	reported map[string]bool

	// setup changes the configuration through the setup tools; nil
	// disables them.
	setup Configurator
	// usage explains usage in each provider's billing terms; nil keeps the
	// plain ledger totals.
	usage UsageExplainer
	// version is reported to MCP clients.
	version string
	// installed notices an update of the binary; nil never does.
	installed InstalledVersion
	// shared is true when one process serves every session.
	shared bool
}

// New creates the MCP server and registers every tool of the contract.
func New(engine *core.Engine, logger *slog.Logger, opts ...Option) *Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{engine: engine, logger: logger, version: "dev"}
	for _, opt := range opts {
		opt(s)
	}
	s.srv = mcp.NewServer(&mcp.Implementation{Name: "aurora-dispatch", Version: s.version}, &mcp.ServerOptions{Instructions: serverInstructions})
	s.registerTools()
	if s.setup != nil {
		s.registerSetupTools()
		s.srv.AddReceivingMiddleware(s.refreshSetup)
	}
	return s
}

// Run serves MCP over the given transport until the context ends.
func (s *Server) Run(ctx context.Context, transport mcp.Transport) error {
	return s.srv.Run(ctx, transport)
}

// fail renders an error carrying its stable code as a failed tool result.
func fail(err error) (*mcp.CallToolResult, error) {
	code := task.CodeOf(err)
	message := task.MessageOf(err)
	body, _ := json.Marshal(map[string]any{
		"error": map[string]string{CodeField: code, MessageField: message},
	})
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}, nil
}

// Field names used in error payloads.
const (
	// CodeField is the stable error code field.
	CodeField = "code"
	// MessageField is the human-readable error field.
	MessageField = "message"
)
