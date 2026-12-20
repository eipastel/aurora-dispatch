// Command aurora-dispatch runs the aurora-dispatch MCP server and its local
// management subcommands. It is the only composition root: it wires
// adapters into the core and nothing else.
//
//	aurora-dispatch [-config FILE] [-state-dir DIR]      serve MCP over stdio
//	aurora-dispatch models available|add|remove|list|test
//	aurora-dispatch usage [--since RFC3339] [--until RFC3339] [--model ID]
//	aurora-dispatch history [--last N]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/adapters/credentials"
	"github.com/eipastel/aurora-dispatch/internal/adapters/history"
	auroramcp "github.com/eipastel/aurora-dispatch/internal/adapters/mcp"
	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/static"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/claudecode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/opencode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/sqlite"
	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
	"github.com/eipastel/aurora-dispatch/internal/cli"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/setup"
	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

// version is the server version reported over MCP. Release builds set it
// from the git tag (see .goreleaser.yaml); a plain go build reports "dev".
var version = "dev"

// main dispatches the subcommands; the default is to serve MCP over stdio.
func main() {
	if err := dispatch(); err != nil {
		fmt.Fprintf(os.Stderr, "aurora-dispatch: %v\n", err)
		os.Exit(1)
	}
}

// dispatch routes os.Args to the subcommands.
func dispatch() error {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "models":
			return cli.Models(args[1:])
		case "usage":
			return cli.Usage(args[1:])
		case "history":
			return cli.History(args[1:])
		case "serve":
			return serve(args[1:])
		case "version", "-v", "--version":
			fmt.Println("aurora-dispatch", version)
			return nil
		case "-h", "--help", "help":
			usage(os.Stdout)
			return nil
		}
	}
	return serve(args)
}

// usage prints the command help.
func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `aurora-dispatch is an MCP server that delegates tasks to AI workers.

Usage:
  aurora-dispatch [-config FILE] [-state-dir DIR]     serve MCP over stdio (default)
  aurora-dispatch models available                    list reachable models
  aurora-dispatch models add <id> --min D --max D     add a model to the catalog
  aurora-dispatch models remove <id>                  remove a model
  aurora-dispatch version                             print the version
  aurora-dispatch models list                         list configured models
  aurora-dispatch models test <id>                    send a trivial prompt
  aurora-dispatch usage [--since T] [--until T] [--model ID]
  aurora-dispatch history [--last N]
`)
}

// serve wires everything and blocks until the context ends.
func serve(args []string) error {
	fs := flagSet()
	configPath := fs.String("config", "", "path to the configuration file")
	stateDir := fs.String("state-dir", "", "runtime state directory, default ~/.aurora-dispatch")
	verbose := fs.Bool("v", false, "log debug output to stderr")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := platform.Load(*configPath)
	if err != nil {
		return err
	}
	if *stateDir != "" {
		cfg.StateDir = *stateDir
	}
	if cfg.StateDir == "" {
		dir, err := platform.DefaultStateDir()
		if err != nil {
			return err
		}
		cfg.StateDir = dir
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	layout := platform.NewLayout(cfg.StateDir)
	if err := layout.Prepare(); err != nil {
		return err
	}
	logger, logClose, err := newLogger(cfg, layout, *verbose)
	if err != nil {
		return err
	}
	defer logClose()
	logger.Info("starting aurora-dispatch", "version", version, "state_dir", cfg.StateDir)
	// Sweep run directories leaked by a previous process that exited
	// without finishing its tasks (ADR-0014). At startup no task is active.
	if removed, err := scratch.New(layout.RunsDir()).SweepStale(nil); err != nil {
		logger.Error("run directory sweep failed", "error", err)
	} else if removed > 0 {
		logger.Info("swept stale run directories", "count", removed)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	engine, service, plans := wire(cfg, *configPath, layout, logger)
	server := auroramcp.New(engine, logger, auroramcp.WithConfigurator(service), auroramcp.WithUsageExplainer(plans), auroramcp.WithVersion(version))
	err = server.Run(ctx, &mcp.StdioTransport{})
	// Give running tasks a moment to finish their cleanup before exiting:
	// a hard exit without it is what leaked run directories in the past.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if shutErr := engine.Shutdown(shutdownCtx); shutErr != nil {
		logger.Error("engine shutdown incomplete", "error", shutErr)
	}
	return err
}

// wire builds the engine from the configuration and the setup service that
// changes it while the server runs. It is the only place where adapters meet.
func wire(cfg platform.File, configPath string, layout platform.Layout, logger *slog.Logger) (*core.Engine, *setup.Service, *usageplan.Service) {
	coreCfg := core.Config{
		Retention:              cfg.Retention(),
		LimitCooldown:          cfg.LimitCooldown(),
		AccountLimitCooldown:   cfg.AccountLimitCooldown(),
		PollInterval:           250 * time.Millisecond,
		ResumePollInterval:     30 * time.Second,
		CheckpointPollInterval: 2 * time.Second,
	}
	pool := credentials.New(cfg.LimitCooldown(), nil)
	guard := usagecap.New(0, nil, logger)
	plans := usageplan.New(nil, nil)
	provider := static.NewWithRestriction(func(p string) routing.ModelStatus {
		switch {
		case !guard.Allowed(p), !plans.Allowed(p):
			return routing.ModelCapped
		case !pool.Available(p):
			return routing.ModelLimited
		}
		return ""
	})
	var runner core.Runner
	switch cfg.Runner {
	case "fake":
		runner = fakeFromConfig(cfg)
	default:
		runner = opencode.New(opencode.Config{
			Binary:      cfg.OpenCode.Binary,
			Agent:       cfg.OpenCode.Agent,
			MaxSteps:    cfg.OpenCode.MaxSteps,
			Timeout:     time.Duration(cfg.OpenCode.TaskTimeoutSeconds) * time.Second,
			Credentials: poolCredentials{pool: pool},
		}, logger)
	}
	claude := claudecode.New(claudecode.Config{Observer: guardObserver{guard: guard}}, logger)
	runner = routingRunner{claude: claude, general: runner}
	var store core.Store
	switch cfg.Store {
	case "memory":
		store = memory.New()
	default:
		sqliteStore, err := sqlite.Open(layout.DatabaseFile())
		if err != nil {
			logger.Error("opening sqlite store failed; falling back to memory", "error", err)
			store = memory.New()
		} else {
			store = sqliteStore
		}
	}
	runs := scratch.New(layout.RunsDir())
	engine := core.NewEngine(coreCfg, store, runs, runner, []core.Provider{provider}, logger,
		core.WithHistory(historyRecorder(layout)))
	plans.Bind(engine, func(provider string) (float64, float64, bool) {
		reading, known, _ := guard.State(provider)
		return reading.SessionPercent, reading.WeeklyPercent, known
	})
	service := setup.New(setup.Deps{
		Plans:      plans,
		ConfigPath: configPath,
		Engine:     engine,
		Provider:   provider,
		Pool:       pool,
		Guard:      guard,
		Claude:     claude,
		Harness:    func(ctx context.Context) ([]string, error) { return opencode.AvailableModels(ctx, cfg.OpenCode.Binary) },
		Logger:     logger,
	})
	service.Apply(cfg)
	return engine, service, plans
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

// flagSet returns the shared serve flags.
func flagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("aurora-dispatch", flag.ContinueOnError)
	return fs
}

// newLogger builds the slog logger: JSON into the rotating log file, with an
// optional stderr echo in verbose mode.
func newLogger(cfg platform.File, layout platform.Layout, verbose bool) (*slog.Logger, func(), error) {
	writer, err := platform.NewRotatingWriter(layout.LogFile(), cfg.LogMaxSize(), cfg.LogBackups())
	if err != nil {
		return nil, nil, err
	}
	var lvl slog.Level
	switch cfg.LogLevel {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	if verbose {
		lvl = slog.LevelDebug
	}
	var sink io.Writer = writer
	if verbose {
		sink = io.MultiWriter(writer, os.Stderr)
	}
	logger := slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: lvl}))
	return logger, func() { _ = writer.Close() }, nil
}
