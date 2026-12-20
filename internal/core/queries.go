package core

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// validateWorkspacePath checks the path shape without touching the disk.
func validateWorkspacePath(workspace string) error {
	if workspace == "" {
		return fmt.Errorf("%w: workspace is required", task.ErrInvalidArgument)
	}
	if !filepath.IsAbs(workspace) {
		return fmt.Errorf("%w: workspace must be an absolute path", task.ErrInvalidWorkspace)
	}
	if filepath.Clean(workspace) != workspace {
		return fmt.Errorf("%w: workspace must be a clean absolute path", task.ErrInvalidWorkspace)
	}
	return nil
}

// Get returns one task by id.
func (e *Engine) Get(ctx context.Context, id string) (task.Task, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	return e.withProgress(ctx, t), nil
}

// List returns tasks, optionally filtered by state.
func (e *Engine) List(ctx context.Context, state task.State) ([]task.Task, error) {
	tasks, err := e.store.Tasks(ctx, state)
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		tasks[i] = e.withProgress(ctx, tasks[i])
	}
	return tasks, nil
}

// withProgress enriches a task with the latest checkpoint progress text.
func (e *Engine) withProgress(ctx context.Context, t task.Task) task.Task {
	cp, ok, err := e.store.LatestCheckpoint(ctx, t.ID)
	if err != nil || !ok {
		return t
	}
	if line := cp.ProgressLine(); line != "" {
		t.Progress = line
	}
	return t
}

// Wait blocks until the given tasks satisfy the mode ("any" or "all") or the
// timeout passes. It never fails because of the timeout.
func (e *Engine) Wait(ctx context.Context, ids []string, mode string, timeout float64) ([]task.Task, bool, error) {
	if len(ids) == 0 {
		return nil, false, fmt.Errorf("%w: task_ids is required", task.ErrInvalidArgument)
	}
	if mode != "any" && mode != "all" {
		return nil, false, fmt.Errorf("%w: mode must be any or all", task.ErrInvalidArgument)
	}
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		timeout = 600
	}
	if err := e.requireTasks(ctx, ids); err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(time.Duration(timeout * float64(time.Second)))
	ticker := time.NewTicker(e.cfg.PollInterval)
	defer ticker.Stop()
	for {
		tasks := e.snapshotTasks(ctx, ids)
		if satisfied(tasks, mode) {
			return tasks, false, nil
		}
		if !time.Now().Before(deadline) {
			return tasks, true, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-ticker.C:
		}
	}
}

// requireTasks fails fast when any id is unknown.
func (e *Engine) requireTasks(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := e.store.Task(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// snapshotTasks loads the current records of the given ids.
func (e *Engine) snapshotTasks(ctx context.Context, ids []string) []task.Task {
	tasks := make([]task.Task, 0, len(ids))
	for _, id := range ids {
		t, err := e.store.Task(ctx, id)
		if err != nil {
			continue // Checked in requireTasks; treated as absent meanwhile.
		}
		tasks = append(tasks, t)
	}
	return tasks
}

// satisfied reports whether the wait condition is met.
func satisfied(tasks []task.Task, mode string) bool {
	final := 0
	for _, t := range tasks {
		if t.State.Final() {
			final++
		}
	}
	if mode == "any" {
		return final > 0
	}
	return final == len(tasks)
}

// Result returns the result bundle of a finished task.
func (e *Engine) Result(ctx context.Context, id string) (task.ResultBundle, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.ResultBundle{}, err
	}
	if !t.State.Final() {
		return task.ResultBundle{}, fmt.Errorf("%w: %s is %s", task.ErrTaskNotFinished, id, t.State)
	}
	bundle, ok, err := e.store.Result(ctx, id)
	if err != nil {
		return task.ResultBundle{}, err
	}
	if !ok {
		return task.ResultBundle{}, fmt.Errorf("%w: result of %s is gone", task.ErrTaskNotFound, id)
	}
	return bundle, nil
}

// Cancel stops a task and returns the final record. Cancelling a final task
// is invalid. The workspace is left as the worker left it (ADR-0011).
func (e *Engine) Cancel(ctx context.Context, id string) (task.Task, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	if t.State.Final() {
		return task.Task{}, fmt.Errorf("%w: %s is %s", task.ErrInvalidState, id, t.State)
	}
	lt, err := e.liveTask(id)
	if err != nil {
		return task.Task{}, err
	}
	lt.cancel()
	select {
	case <-lt.done:
	case <-ctx.Done():
		return task.Task{}, ctx.Err()
	}
	return e.store.Task(ctx, id)
}

// Resume continues a paused task, on the given model when provided,
// otherwise on the router's choice.
func (e *Engine) Resume(ctx context.Context, id, model string, allowSwitch *bool) (task.Task, error) {
	t, err := e.store.Task(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	if t.State != task.StatePausedByLimit {
		return task.Task{}, fmt.Errorf("%w: %s is %s, not paused_by_limit", task.ErrInvalidState, id, t.State)
	}
	if model != "" && !e.cat.has(model) {
		return task.Task{}, fmt.Errorf("%w: %s is not configured", task.ErrModelNotFound, model)
	}
	if err := e.applyResume(ctx, id, model, allowSwitch); err != nil {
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

// SetModels replaces the configured models while the engine runs, in
// preference order. Tasks already running keep their model; the next routing
// decision sees the new list.
func (e *Engine) SetModels(models []ModelConfig) {
	e.cat.setModels(models)
}

// Models lists every configured model with live status and running counts.
func (e *Engine) Models(ctx context.Context) ([]routing.ModelInfo, error) {
	return e.cat.snapshot(ctx, e.now())
}

// TaskUsage returns the usage entries recorded for one task, per attempt.
func (e *Engine) TaskUsage(ctx context.Context, id string) ([]task.Usage, error) {
	if _, err := e.store.Task(ctx, id); err != nil {
		return nil, err
	}
	return e.store.TaskUsage(ctx, id)
}

// UsageTotals aggregates the usage ledger, filtered and grouped.
func (e *Engine) UsageTotals(ctx context.Context, from, to *time.Time, model string) (UsageTotals, error) {
	return e.store.UsageTotals(ctx, from, to, model)
}

// liveTask returns the runtime handle of a non-final task.
func (e *Engine) liveTask(id string) (*liveTask, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	lt, ok := e.live[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s is not running", task.ErrInvalidState, id)
	}
	return lt, nil
}

// Shutdown cancels every live task and waits for their goroutines to end.
func (e *Engine) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	live := make([]*liveTask, 0, len(e.live))
	for _, lt := range e.live {
		live = append(live, lt)
	}
	e.mu.Unlock()
	for _, lt := range live {
		lt.cancel()
	}
	for _, lt := range live {
		select {
		case <-lt.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
