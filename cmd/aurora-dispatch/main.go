// Command aurora-dispatch runs the aurora-dispatch MCP server and its local
// management subcommands. It is the only composition root: it wires
// adapters into the core and nothing else.
//
//	aurora-dispatch [-config FILE] [-state-dir DIR]      serve MCP over stdio
//	aurora-dispatch -http ADDR                           serve every session from one process
//	aurora-dispatch install|uninstall [agent...] [--yes]
//	aurora-dispatch doctor
//	aurora-dispatch update
//	aurora-dispatch models available|add|remove|list|test
//	aurora-dispatch usage [--since RFC3339] [--until RFC3339] [--model ID]
//	aurora-dispatch history [--last N]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/agentcli"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/claudecode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/codex"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/cursor"
	"github.com/eipastel/aurora-dispatch/internal/adapters/installer/opencode"
	"github.com/eipastel/aurora-dispatch/internal/cli"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/platform"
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
		case "install", "uninstall", "doctor":
			return agentCommand(args[0], args[1:])
		case "update":
			return updateCommand(args[1:])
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

// agentCommand runs install, uninstall or doctor against the agents of this
// machine.
func agentCommand(name string, args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("user home: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this binary: %w", err)
	}
	agents := cli.Agents{
		Installers: []core.Installer{
			claudecode.New(agentcli.Exec, exec.LookPath),
			codex.New(agentcli.Exec, exec.LookPath),
			opencode.New(agentcli.Exec, exec.LookPath, opencode.ConfigDir(home, os.Getenv("XDG_CONFIG_HOME"))),
			cursor.New(home),
		},
		Executable: executable,
		In:         os.Stdin,
		Out:        os.Stdout,
		LookPath:   exec.LookPath,
	}
	switch name {
	case "install":
		return agents.Install(args)
	case "uninstall":
		return agents.Uninstall(args)
	default:
		return agents.Doctor(args)
	}
}

// usage prints the command help.
func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `aurora-dispatch is an MCP server that delegates tasks to AI workers.

Usage:
  aurora-dispatch [-config FILE] [-state-dir DIR]     serve MCP over stdio (default)
  aurora-dispatch -http 127.0.0.1:4517                serve every session from one process
  aurora-dispatch install [agent...] [--yes]          register with AI agents
  aurora-dispatch uninstall [agent...] [--yes]        remove the registrations
  aurora-dispatch doctor                              report what is missing
  aurora-dispatch update                              install the latest release now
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

// serve wires everything and blocks until the client leaves or the process
// is told to stop.
func serve(args []string) error {
	// The harness of a worker may have this server registered: a worker that
	// could delegate would hand its own task on without end (ADR-0023).
	if id := os.Getenv(core.WorkerTaskEnv); id != "" {
		return fmt.Errorf("not started: this is the worker of task %s, and workers cannot delegate", id)
	}
	opts, err := parseServeFlags(args)
	if err != nil {
		return err
	}
	if opts.configPath, err = platform.ConfigPath(opts.configPath, opts.stateDir); err != nil {
		return err
	}
	cfg, err := loadConfig(opts)
	if err != nil {
		return err
	}
	layout := platform.NewLayout(cfg.StateDir)
	if err := layout.Prepare(); err != nil {
		return err
	}
	logger, logClose, err := newLogger(cfg, layout, opts.verbose)
	if err != nil {
		return err
	}
	defer logClose()
	logger.Info("starting aurora-dispatch", "version", version, "state_dir", cfg.StateDir)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if updateAtStart(ctx, cfg, logger) {
		return restart()
	}
	// Before the wiring, so a second shared server stops without side effects.
	var listener net.Listener
	if opts.httpAddr != "" {
		if listener, err = listenLocal(opts.httpAddr); err != nil {
			return err
		}
		defer func() { _ = listener.Close() }()
	}
	a, err := wire(cfg, opts.configPath, layout, logger)
	if err != nil {
		logger.Error("startup failed", "error", err)
		return err
	}
	if listener != nil {
		if err := a.runHTTP(ctx, listener); !errors.Is(err, errNewVersion) {
			return err
		}
		return restart()
	}
	return a.run(ctx, &mcp.StdioTransport{})
}

// serveOptions are the command line flags of the server.
type serveOptions struct {
	configPath, stateDir string
	// httpAddr is the loopback address of a shared server; empty serves stdio.
	httpAddr string
	verbose  bool
}

// parseServeFlags reads the server flags.
func parseServeFlags(args []string) (serveOptions, error) {
	var opts serveOptions
	fs := flagSet()
	fs.StringVar(&opts.configPath, "config", "", "path to the configuration file, default config.json in the state directory")
	fs.StringVar(&opts.stateDir, "state-dir", "", "runtime state directory, default ~/.aurora-dispatch")
	fs.StringVar(&opts.httpAddr, "http", "", "serve every agent session over HTTP on this loopback address instead of stdio")
	fs.BoolVar(&opts.verbose, "v", false, "log debug output to stderr")
	err := fs.Parse(args)
	return opts, err
}

// loadConfig loads and validates the configuration, with the state directory
// resolved.
func loadConfig(opts serveOptions) (platform.File, error) {
	cfg, err := platform.Load(opts.configPath)
	if err != nil {
		return platform.File{}, err
	}
	if opts.stateDir != "" {
		cfg.StateDir = opts.stateDir
	}
	if cfg.StateDir == "" {
		dir, err := platform.DefaultStateDir()
		if err != nil {
			return platform.File{}, err
		}
		cfg.StateDir = dir
	}
	if err := cfg.Validate(); err != nil {
		return platform.File{}, err
	}
	return cfg, nil
}

// flagSet returns the shared serve flags.
func flagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("aurora-dispatch", flag.ContinueOnError)
	return fs
}
