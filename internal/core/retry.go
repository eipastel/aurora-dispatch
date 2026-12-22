package core

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

const (
	// maxTransientFailures caps the failed attempts of one task.
	maxTransientFailures = 4
	// defaultTransientRetryDelay applies when the config sets no delay.
	defaultTransientRetryDelay = 10 * time.Second
)

// transientFailures remembers the provider and connection failures of a task.
type transientFailures struct {
	total int
	// model is where the last failure happened, so a second one in a row on
	// it is recognised.
	model string
}

// retryTransient decides what follows a failure that another attempt may not
// repeat: the first one on a model waits and runs again, the second one in a
// row moves to another model (ADR-0028). The model is not rested: other tasks
// may still use it. It returns whether the attempt loop goes on.
func (e *Engine) retryTransient(ctx context.Context, t task.Task, st *attemptState, ls *loopState, model string, outcome Outcome) bool {
	ls.failures.total++
	detail := fmt.Sprintf("%s (failed attempts: %d)", outcome.Detail, ls.failures.total)
	if ls.failures.total >= maxTransientFailures {
		e.finalizeFailed(ctx, t, st, detail)
		return false
	}
	cp, _, _ := e.scratch.ReadCheckpoint(t.ID)
	ls.brief = buildBrief(t, cp, model, outcome.Detail, e.now())
	// Recorded as a handoff only if the next attempt runs on another model.
	ls.pauseReason = outcome.Detail
	e.logger.Info("task retrying after a transient failure", "task", t.ID, "model", model,
		"attempt", ls.failures.total, "reason", outcome.Detail)
	if ls.failures.model == model {
		e.exclude(ctx, ls.excluded, model, outcome)
	} else {
		ls.failures.model = model
		e.waitBeforeRetry(ctx)
	}
	if ctx.Err() != nil {
		e.finalizeStopped(ctx, t, st)
		return false
	}
	// A retry never waits for a quota, unlike a limit.
	if _, err := e.pickModel(ctx, t, ls.excluded); err != nil {
		e.finalizeFailed(ctx, t, st, detail)
		return false
	}
	return true
}

// waitBeforeRetry gives a passing problem time to pass, or returns as soon as
// the task is stopped.
func (e *Engine) waitBeforeRetry(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(cmp.Or(e.cfg.TransientRetryDelay, defaultTransientRetryDelay)):
	}
}
