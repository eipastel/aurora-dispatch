package core

import (
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Cancel stops a task and returns the final record. Cancelling a final task
// is invalid. The workspace is left as the worker left it (ADR-0011). A task
// of another server process is asked to stop; when that takes too long, the
// record returned is not final yet (ADR-0022).
func (e *Engine) Cancel(ctx context.Context, id string) (task.Task, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	if t.State.Final() {
		return task.Task{}, fmt.Errorf("%w: %s is %s", task.ErrInvalidState, id, t.State)
	}
	lt, ok := e.liveTask(id)
	if !ok {
		return e.cancelElsewhere(ctx, id)
	}
	lt.cancel(nil)
	select {
	case <-lt.done:
	case <-ctx.Done():
		return task.Task{}, ctx.Err()
	}
	return e.store.Task(ctx, id)
}

// Resume continues a paused or interrupted task, on the given model when
// provided, otherwise on the router's choice.
func (e *Engine) Resume(ctx context.Context, id, model string, allowSwitch *bool) (task.Task, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	if t.State != task.StatePausedByLimit && t.State != task.StateInterrupted {
		return task.Task{}, fmt.Errorf("%w: %s is %s; only paused_by_limit and interrupted tasks can be resumed", task.ErrInvalidState, id, t.State)
	}
	if model != "" && !e.cat.has(model) {
		return task.Task{}, fmt.Errorf("%w: %s is not configured", task.ErrModelNotFound, model)
	}
	if t.State == task.StateInterrupted {
		err = e.restart(ctx, t, model, allowSwitch)
	} else {
		err = e.applyResume(ctx, id, model, allowSwitch)
	}
	if err != nil {
		return task.Task{}, err
	}
	return e.awaitRunning(ctx, id)
}

// applyResume stores the resume overrides and wakes the waiting goroutine.
func (e *Engine) applyResume(ctx context.Context, id, model string, allowSwitch *bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	lt, ok := e.live[id]
	if !ok {
		return fmt.Errorf("%w: %s is not waiting for a resume", task.ErrInvalidState, id)
	}
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return err
	}
	if model != "" {
		t.ForcedModel = model
		t.Model = model
	}
	if allowSwitch != nil {
		t.AllowModelSwitch = *allowSwitch
	}
	if err := e.store.PutTask(ctx, t); err != nil {
		return err
	}
	// The channel holds one pending signal, so a resume that arrives before
	// the task starts waiting is not lost.
	select {
	case lt.resume <- struct{}{}:
	default:
	}
	return nil
}

// awaitRunning polls until a resumed task reports running or reaches a
// final state, so callers observe the effect of their call.
func (e *Engine) awaitRunning(ctx context.Context, id string) (task.Task, error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		t, err := e.store.Task(ctx, id)
		if err != nil {
			return task.Task{}, err
		}
		if t.State == task.StateRunning || t.State.Final() {
			return t, nil
		}
		if !time.Now().Before(deadline) {
			return t, nil
		}
		time.Sleep(e.cfg.PollInterval)
	}
}
