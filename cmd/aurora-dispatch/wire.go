package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/adapters/credentials"
	"github.com/eipastel/aurora-dispatch/internal/adapters/gitchanges"
	"github.com/eipastel/aurora-dispatch/internal/adapters/history"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installed"
	auroramcp "github.com/eipastel/aurora-dispatch/internal/adapters/mcp"
	"github.com/eipastel/aurora-dispatch/internal/adapters/projectguide"
	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/static"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/claudecode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/opencode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/sqlite"
	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/setup"
	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

// shutdownTimeout bounds how long running tasks get to finish their cleanup.
const shutdownTimeout = 10 * time.Second

// app is the wired server and what it must close when it stops.
type app struct {
	cfg     platform.File
	layout  platform.Layout
	logger  *slog.Logger
	store   core.Store
	engine  *core.Engine
	service *setup.Service
	plans   *usageplan.Service
	guard   *usagecap.Guard
	// restore puts back workspace files a stopped process left replaced.
	restore maintenanceStep
	// installed notices an update of the binary; nil never does.
	installed *installed.Binary
}

// limits groups what says whether a provider may be used right now.
type limits struct {
	pool  *credentials.Pool
	guard *usagecap.Guard
	plans *usageplan.Service
}

// restriction implements the check of the static provider. It waits for the
// account usage to be read, so routing never risks a cap.
func (l limits) restriction(provider string) routing.ModelStatus {
	switch {
	case !l.guard.Allowed(provider), !l.plans.Allowed(provider):
		return routing.ModelCapped
	case !l.pool.Available(provider):
		return routing.ModelLimited
	}
	return ""
}

// lastKnownRestriction is restriction for listings: it answers at once and
// leaves a needed usage reading running in the background.
func (l limits) lastKnownRestriction(provider string) routing.ModelStatus {
	view := l.guard.Peek(provider)
	switch {
	case view.Reason != "", !l.plans.Allowed(provider):
		return routing.ModelCapped
	case view.Unread:
		return routing.ModelChecking
	case !l.pool.Available(provider):
		return routing.ModelLimited
	}
	return ""
}

// wire builds the engine from the configuration and the setup service that
// changes it while the server runs. It is the only place where adapters meet.
func wire(cfg platform.File, configPath string, layout platform.Layout, logger *slog.Logger) (*app, error) {
	store, err := openStore(cfg, layout)
	if err != nil {
		return nil, err
	}
	l := limits{
		pool:  credentials.New(cfg.LimitCooldown(), nil),
		guard: usagecap.New(0, nil, logger),
		plans: usageplan.New(nil, nil),
	}
	provider := static.NewWithRestriction(l.restriction, l.lastKnownRestriction)
	claude := claudecode.New(claudecode.Config{
		Observer:     guardObserver{guard: l.guard},
		Timeout:      time.Duration(cfg.OpenCode.TaskTimeoutSeconds) * time.Second,
		StallTimeout: cfg.StallTimeout(),
	}, logger)
	general, restore := buildRunner(cfg, layout, l.pool, logger)
	runner := routingRunner{claude: claude, general: general}
	engine := core.NewEngine(coreConfig(cfg), store, scratch.New(layout.RunsDir()), runner,
		[]core.Provider{provider}, logger, core.WithHistory(historyRecorder(layout)),
		// The opencode runner swaps these two while a task runs.
		core.WithChangeTracker(gitchanges.New("opencode.json", ".opencode/opencode.json")),
		core.WithProjectReader(projectguide.New()))
	l.plans.Bind(engine, func(name string) (float64, float64, bool) {
		reading, known, _ := l.guard.State(name)
		return reading.SessionPercent, reading.WeeklyPercent, known
	})
	service := setup.New(setup.Deps{
		Plans:      l.plans,
		ConfigPath: configPath,
		Engine:     engine,
		Provider:   provider,
		Pool:       l.pool,
		Guard:      l.guard,
		Claude:     claude,
		Harness: func(ctx context.Context) ([]string, error) {
			return opencode.AvailableModels(ctx, cfg.OpenCode.Binary)
		},
		Logger: logger,
	})
	service.Apply(cfg)
	a := &app{cfg: cfg, layout: layout, logger: logger, store: store,
		engine: engine, service: service, plans: l.plans, guard: l.guard, restore: restore}
	if path, err := os.Executable(); err != nil {
		logger.Warn("updates will not be noticed", "error", err)
	} else {
		a.installed = installed.New(path, version)
	}
	return a, nil
}

// replaced reports whether another version was installed over this one.
func (a *app) replaced(ctx context.Context) bool {
	return a.installed != nil && a.installed.Replacement(ctx) != ""
}

// run serves MCP to one session on the transport until it closes or ctx ends.
func (a *app) run(ctx context.Context, transport mcp.Transport) error {
	return a.serve(ctx, func(opts []auroramcp.Option) error {
		if a.installed != nil {
			opts = append(opts, auroramcp.WithInstalledVersion(a.installed))
		}
		return auroramcp.New(a.engine, a.logger, opts...).Run(ctx, transport)
	})
}

// serve runs listen with the options of its MCP servers until it returns, then
// stops the updates, maintenance, the background usage reads, the engine and
// the store, in that order.
func (a *app) serve(ctx context.Context, listen func([]auroramcp.Option) error) error {
	opts := []auroramcp.Option{
		auroramcp.WithConfigurator(a.service), auroramcp.WithUsageExplainer(a.plans), auroramcp.WithVersion(version),
	}
	stopMaintenance := startMaintenance(ctx, maintenanceInterval, a.logger, a.maintenanceSteps()...)
	stopUpdates := a.startUpdates(ctx)
	err := listen(opts)
	stopUpdates()
	stopMaintenance()
	a.guard.Close()
	// Give running tasks a moment to finish their cleanup before exiting:
	// a hard exit without it is what leaked run directories in the past.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if shutErr := a.engine.Shutdown(shutdownCtx); shutErr != nil {
		a.logger.Error("engine shutdown incomplete", "error", shutErr)
	}
	if closeErr := a.store.Close(); closeErr != nil {
		a.logger.Error("close store", "error", closeErr)
	}
	return err
}

// coreConfig translates the operator configuration for the engine.
func coreConfig(cfg platform.File) core.Config {
	return core.Config{
		Retention:              cfg.Retention(),
		TimeLimit:              time.Duration(cfg.OpenCode.TaskTimeoutSeconds) * time.Second,
		LimitCooldown:          cfg.LimitCooldown(),
		AccountLimitCooldown:   cfg.AccountLimitCooldown(),
		PollInterval:           250 * time.Millisecond,
		ResumePollInterval:     30 * time.Second,
		CheckpointPollInterval: 2 * time.Second,
	}
}

// openStore opens the configured task store. A database that cannot be opened
// stops the server: a silent in-memory store would lose tasks and usage.
func openStore(cfg platform.File, layout platform.Layout) (core.Store, error) {
	if cfg.Store == "memory" {
		return memory.New(), nil
	}
	store, err := sqlite.Open(layout.DatabaseFile())
	if err != nil {
		return nil, fmt.Errorf("open the task store %s (fix or move the file, or set \"store\": \"memory\" "+
			"in the configuration): %w", layout.DatabaseFile(), err)
	}
	return store, nil
}

// buildRunner builds the runner of the models that are not claude accounts,
// and the chore that restores the workspaces its dead processes left behind.
func buildRunner(cfg platform.File, layout platform.Layout, pool *credentials.Pool, logger *slog.Logger) (core.Runner, maintenanceStep) {
	if cfg.Runner == "fake" {
		return fakeFromConfig(cfg), func(context.Context) error { return nil }
	}
	runner := opencode.New(opencode.Config{
		Binary:       cfg.OpenCode.Binary,
		Agent:        cfg.OpenCode.Agent,
		MaxSteps:     cfg.OpenCode.MaxSteps,
		Timeout:      time.Duration(cfg.OpenCode.TaskTimeoutSeconds) * time.Second,
		StallTimeout: cfg.StallTimeout(),
		Credentials:  poolCredentials{pool: pool},
		StateDir:     layout.HarnessDir(),
	}, logger)
	return runner, runner.RestoreAbandoned
}

// historyRecorder builds the task history writer.
func historyRecorder(layout platform.Layout) core.HistoryRecorder {
	return history.New(layout.HistoryDir())
}

// fakeFromConfig builds the fake runner, scripted when the config asks for
// it and defaulting to the well-behaved deliverable writer.
func fakeFromConfig(cfg platform.File) core.Runner {
	if cfg.Fake == nil {
		return fake.New()
	}
	steps := make([]fake.ScriptStep, 0, len(cfg.Fake.Steps))
	for _, s := range cfg.Fake.Steps {
		step := fake.ScriptStep{
			Model:   s.Model,
			Status:  s.Status,
			Summary: s.Summary,
			Detail:  s.Detail,
			Write:   s.Write,
			Delay:   time.Duration(s.DelayMS) * time.Millisecond,
		}
		if s.Checkpoint != nil {
			step.Checkpoint = &task.Checkpoint{
				Plan:         s.Checkpoint.Plan,
				Done:         s.Checkpoint.Done,
				FilesTouched: s.Checkpoint.FilesTouched,
				Remaining:    s.Checkpoint.Remaining,
				Note:         s.Checkpoint.Note,
				UpdatedAt:    time.Now(),
			}
		}
		steps = append(steps, step)
	}
	return fake.NewScripted(steps)
}
