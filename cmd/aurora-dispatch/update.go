package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/selfupdate"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// updatePollInterval is how often a server looks whether a check for updates
// is due. The updater itself decides how often one is made.
const updatePollInterval = time.Minute

// newUpdater builds the updater of this binary.
func newUpdater(stateDir string, logger *slog.Logger) (*selfupdate.Updater, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("find this binary: %w", err)
	}
	return selfupdate.New(selfupdate.Config{
		Executable: executable,
		Version:    version,
		StateDir:   stateDir,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
	}, logger), nil
}

// updateCommand installs the latest release now.
func updateCommand(args []string) error {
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
	updater, err := newUpdater(cfg.StateDir, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	installed, err := updater.Now(ctx)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if installed == "" {
		fmt.Println("aurora-dispatch is up to date.")
		return nil
	}
	fmt.Printf("Installed aurora-dispatch %s. Open new agent sessions to use it.\n", installed)
	return nil
}

// startUpdates checks for new releases while the server runs, unless the
// configuration turns it off. It runs apart from the maintenance, which a
// download would hold up. The returned function stops it.
func (a *app) startUpdates(ctx context.Context) func() {
	if !a.cfg.AutoUpdates() {
		return func() {}
	}
	updater, err := newUpdater(a.cfg.StateDir, a.logger)
	if err != nil {
		a.logger.Warn("automatic updates are off", "error", err)
		return func() {}
	}
	return startMaintenance(ctx, updatePollInterval, a.logger, func(ctx context.Context) error {
		_, err := updater.Auto(ctx)
		return err
	})
}
