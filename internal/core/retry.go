package core

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

const (
	// maxFailedAttempts caps the attempts of one task that end in a provider
	// failure or a stall.
	maxFailedAttempts = 4
	// defaultTransientRetryDelay applies when the config sets no delay.
	defaultTransientRetryDelay = 10 * time.Second
)

// failedAttempts remembers the provider failures and stalls of a task.
type failedAttempts struct {
	total int
	// model is where the last provider failure happened, so a second one in a
	// row on it is recognised.
	model string
}

// retryTransient decides what follows a failure that another attempt may not
// repeat: the first one on a model waits and runs again, the second one in a
// row moves to another model (ADR-0028). The model is not rested: other tasks
// may still use it. It returns whether the attempt loop goes on.
func (e *Engine) retryTransient(ctx context.Context, t task.Task, st *attemptState, ls *loopState, model string, outcome Outcome) bool {
	detail, capped := ls.failures.count(outcome)
	if capped {
		e.finalizeFailed(ctx, t, st, detail)
		return false
	}
	e.briefNextAttempt(t, ls, model, outcome.Detail)
	e.logger.Info("task retrying after a transient failure", "task", t.ID, "model", model,
		"attempt", ls.failures.total, "reason", outcome.Detail)
	if ls.failures.model == model {
		e.exclude(ctx, ls.excluded, model, outcome)
	} else {
		ls.failures.model = model
		e.waitBeforeRetry(ctx)
	}
	return e.modelLeft(ctx, t, st, ls, func() { e.finalizeFailed(ctx, t, st, detail) })
}

// handoffStalled moves a task off a model whose worker hung: the model is not
// tried again for this task, although other tasks may use it. With no model
// left the task is interrupted, so the supervisor can resume it (ADR-0029).
// It returns whether the attempt loop goes on.
func (e *Engine) handoffStalled(ctx context.Context, t task.Task, st *attemptState, ls *loopState, model string, outcome Outcome) bool {
	detail, capped := ls.failures.count(outcome)
	interrupt := func() { e.finalizeInterrupted(ctx, t, st, detail+resumeHint) }
	if capped && ctx.Err() == nil {
		interrupt()
		return false
	}
	e.briefNextAttempt(t, ls, model, outcome.Detail)
	e.logger.Info("task leaving a stalled model", "task", t.ID, "model", model,
		"attempt", ls.failures.total, "reason", outcome.Detail)
	ls.excluded[model] = exclusion{stalled: true}
	return e.modelLeft(ctx, t, st, ls, interrupt)
}

// count adds a failed attempt and returns its error text and whether the task
// has used up its attempts.
func (f *failedAttempts) count(outcome Outcome) (detail string, capped bool) {
	f.total++
	return fmt.Sprintf("%s (failed attempts: %d)", outcome.Detail, f.total), f.total >= maxFailedAttempts
}

// briefNextAttempt tells the next worker where this one stopped and why.
func (e *Engine) briefNextAttempt(t task.Task, ls *loopState, model, reason string) {
	cp, _, _ := e.scratch.ReadCheckpoint(t.ID)
	ls.brief = buildBrief(t, cp, model, reason, e.now())
	// Recorded as a handoff only if the next attempt runs on another model.
	ls.pauseReason = reason
}

// modelLeft reports whether another attempt can start, and stores the final
// state when not. Unlike after a limit, it never waits for a quota.
func (e *Engine) modelLeft(ctx context.Context, t task.Task, st *attemptState, ls *loopState, giveUp func()) bool {
	if ctx.Err() != nil {
		e.finalizeStopped(ctx, t, st)
		return false
	}
	if _, err := e.pickModel(ctx, t, ls.excluded); err != nil {
		giveUp()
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
