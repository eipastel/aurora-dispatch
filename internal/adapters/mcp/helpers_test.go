package mcp

import (
	"log/slog"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

// newTestEngine builds an engine with fakes for handler tests.
func newTestEngine(t *testing.T, scripts ...runnerfake.Script) (*core.Engine, *fake.Provider) {
	t.Helper()
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "easy"),
		fake.Simple("strong/b", "medium", "critical"),
	)
	engine := core.NewEngine(core.Config{
		Models: []core.ModelConfig{
			{ID: "cheap/a", Min: "trivial", Max: "easy"},
			{ID: "strong/b", Min: "medium", Max: "critical"},
		},
		PollInterval:       10 * time.Millisecond,
		ResumePollInterval: 10 * time.Millisecond,
		Retention:          time.Hour,
	}, memory.New(), scratch.New(t.TempDir()), runnerfake.New(scripts...), []core.Provider{provider}, testLogger())
	return engine, provider
}

// testLogger returns a logger that discards everything.
func testLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
