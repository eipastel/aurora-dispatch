package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/history"
)

const (
	// maintenanceInterval is the pause between maintenance passes (ADR-0020).
	maintenanceInterval = 30 * time.Second
	// historyPruneInterval is how often old history is deleted.
	historyPruneInterval = 24 * time.Hour
)

// maintenanceStep is one periodic chore of the server.
type maintenanceStep func(context.Context) error

// maintenanceSteps lists the chores of every pass, in order.
func (a *app) maintenanceSteps() []maintenanceStep {
	prune := func(context.Context) error {
		return history.Prune(a.layout.HistoryDir(), a.cfg.HistoryRetention(), time.Now())
	}
	return []maintenanceStep{
		// For the tasks that wait for a model while no tool is called.
		func(context.Context) error { return a.service.Refresh() },
		a.engine.Maintain,
		// After Maintain, which removes the run directories of dead servers.
		a.restore,
		every(historyPruneInterval, time.Now, prune),
	}
}

// every limits a step to one run per period, the first one at once.
func every(period time.Duration, now func() time.Time, step maintenanceStep) maintenanceStep {
	var last time.Time
	return func(ctx context.Context) error {
		if !last.IsZero() && now().Sub(last) < period {
			return nil
		}
		last = now()
		return step(ctx)
	}
}

// startMaintenance runs the steps now and then every interval, in one
// goroutine. The returned function stops it and waits for it to end.
func startMaintenance(ctx context.Context, interval time.Duration, logger *slog.Logger, steps ...maintenanceStep) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			for _, step := range steps {
				if err := step(ctx); err != nil && ctx.Err() == nil {
					logger.Error("maintenance failed", "error", err)
				}
			}
			select {
			case <-ctx.Done():
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
