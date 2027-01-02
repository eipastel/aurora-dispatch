package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

const (
	// restartedEnv marks a server another one started to change its version.
	restartedEnv = "AURORA_RESTARTED"
	// startUpdateTimeout bounds how long an update may delay a start.
	startUpdateTimeout = 10 * time.Second
	// idleCheckInterval is how often a shared server looks whether it can
	// change to a newly installed version. It only reads the file's date.
	idleCheckInterval = 5 * time.Second
)

// errNewVersion ends a shared server so that the installed version takes over.
var errNewVersion = errors.New("another version was installed")

// updateAtStart installs a due update before serving and reports whether the
// installed binary must take over. A failure only means this version serves.
func updateAtStart(ctx context.Context, cfg platform.File, logger *slog.Logger) bool {
	if !cfg.AutoUpdates() || os.Getenv(restartedEnv) != "" {
		return false
	}
	updater, err := newUpdater(cfg.StateDir, logger)
	if err != nil {
		logger.Warn("automatic updates are off", "error", err)
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, startUpdateTimeout)
	defer cancel()
	version, err := updater.Auto(ctx)
	if err != nil {
		logger.Warn("no update at start", "error", err)
	}
	return version != ""
}

// restart runs the installed binary in place of this process, with the same
// arguments and standard streams.
func restart() error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this binary: %w", err)
	}
	if err := runInstalled(executable); err != nil {
		return fmt.Errorf("start the installed version: %w", err)
	}
	return nil
}
