package main

import (
	"io"
	"log/slog"
	"os"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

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
