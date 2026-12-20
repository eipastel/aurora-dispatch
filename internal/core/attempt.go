package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// attemptWithCheckpointPolling runs one worker execution while a poller
// records the checkpoints the worker writes along the way.
func (e *Engine) attemptWithCheckpointPolling(ctx context.Context, t task.Task, model, runDir, brief string) Outcome {
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		e.pollCheckpoints(ctx, t.ID, stop)
	}()
	outcome := e.attempt(ctx, t, model, runDir, brief)
	close(stop)
	wg.Wait()
	return outcome
}

// pollCheckpoints records new checkpoints of a running task until stopped.
func (e *Engine) pollCheckpoints(ctx context.Context, taskID string, stop chan struct{}) {
	last := time.Time{}
	record := func() {
		cp, ok, err := e.scratch.ReadCheckpoint(taskID)
		if err != nil || !ok || !cp.UpdatedAt.After(last) {
			return
		}
		last = cp.UpdatedAt
		if err := e.store.PutCheckpoint(ctx, taskID, cp); err != nil {
			e.logger.Error("store checkpoint", "task", taskID, "error", err)
		}
	}
	record() // Pick up what an earlier attempt already wrote.
	if e.cfg.CheckpointPollInterval <= 0 {
		return
	}
	ticker := time.NewTicker(e.cfg.CheckpointPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			record()
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			record()
		}
	}
}

// attempt runs one worker execution on the given model.
func (e *Engine) attempt(ctx context.Context, t task.Task, model, runDir, brief string) Outcome {
	release, err := e.cat.acquire(ctx, model)
	if err != nil {
		return Outcome{Status: OutcomeFailed, Detail: "cancelled while waiting for the provider queue"}
	}
	defer release()
	e.setRunning(t.ID, model)
	checkpointPath := filepath.Join(runDir, "checkpoint.json")
	spec := RunnerSpec{
		TaskID:         t.ID,
		Model:          model,
		Workspace:      t.Workspace,
		RunDir:         runDir,
		CheckpointPath: checkpointPath,
		Prompt:         BuildPrompt(t, brief, checkpointPath),
		Deliverables:   t.Deliverables,
	}
	started := e.now()
	outcome, err := e.runner.Run(ctx, spec)
	seconds := e.now().Sub(started).Seconds()
	if err != nil {
		if ctx.Err() != nil {
			return Outcome{Status: OutcomeFailed, Detail: "worker stopped: task cancelled"}
		}
		return Outcome{Status: OutcomeFailed, Detail: err.Error()}
	}
	outcome.Duration = time.Duration(seconds * float64(time.Second))
	if outcome.Summary == "" {
		outcome.Summary = defaultSummary(outcome)
	}
	outcome.Usage.Model = model
	outcome.Usage.Provider, _ = splitModelID(model)
	outcome.Usage.DurationSeconds = seconds
	return outcome
}

// splitModelID splits <provider>/<model>, keeping the rest of the id intact
// when the model part itself contains slashes.
func splitModelID(id string) (provider, model string) {
	if i := strings.Index(id, "/"); i >= 0 {
		return id[:i], id
	}
	return "", id
}

// defaultSummary builds a summary when the worker left none.
func defaultSummary(o Outcome) string {
	switch o.Status {
	case OutcomeCompleted:
		return "Worker reported completion without a summary."
	case OutcomeLimitHit:
		return "The model hit its usage limit."
	default:
		return "The worker failed."
	}
}

// setRunning stores the running transition with the current model.
func (e *Engine) setRunning(id, model string) {
	ctx := context.Background()
	t, err := e.store.Task(ctx, id)
	if err != nil {
		e.logger.Error("load task for running transition", "task", id, "error", err)
		return
	}
	if t.State != task.StateQueued && t.State != task.StatePausedByLimit && t.State != task.StateRunning {
		return
	}
	t.State = task.StateRunning
	t.Model = model
	t.UpdatedAt = e.now()
	if err := e.store.PutTask(ctx, t); err != nil {
		e.logger.Error("store running transition", "task", id, "error", err)
	}
	e.logger.Info("worker started", "task", id, "model", model)
}

// recordLimitPause moves a task to paused_by_limit and returns the record.
func (e *Engine) recordLimitPause(t task.Task, model string) task.Task {
	ctx := context.Background()
	stored, err := e.store.Task(ctx, t.ID)
	if err != nil {
		e.logger.Error("load task for limit pause", "task", t.ID, "error", err)
		return t
	}
	stored.State = task.StatePausedByLimit
	stored.Model = model
	stored.UpdatedAt = e.now()
	if err := e.store.PutTask(ctx, stored); err != nil {
		e.logger.Error("store limit pause", "task", t.ID, "error", err)
	}
	return stored
}

// recordHandoff stores a model change on the task record.
func (e *Engine) recordHandoff(t task.Task, from, to, reason string) task.Task {
	ctx := context.Background()
	stored, err := e.store.Task(ctx, t.ID)
	if err != nil {
		e.logger.Error("load task for handoff", "task", t.ID, "error", err)
		return t
	}
	stored.HandoffCount++
	stored.Handoffs = append(stored.Handoffs, task.HandoffRecord{
		FromModel: from,
		ToModel:   to,
		Reason:    reason,
		At:        e.now(),
	})
	stored.Model = to
	stored.UpdatedAt = e.now()
	if err := e.store.PutTask(ctx, stored); err != nil {
		e.logger.Error("store handoff", "task", t.ID, "error", err)
	}
	e.logger.Info("task handed off", "task", t.ID, "from", from, "to", to, "reason", reason)
	return stored
}

// pauseAndWait parks a task until a model becomes available, the supervisor
// resumes it, or the context ends. It returns whether to continue and the
// possibly updated task record.
func (e *Engine) pauseAndWait(ctx context.Context, lt *liveTask, t task.Task, tried map[string]bool, reason string) (bool, task.Task) {
	ticker := time.NewTicker(e.cfg.ResumePollInterval)
	defer ticker.Stop()
	for {
		models, err := e.cat.snapshot(ctx, e.now())
		if err == nil && e.selectable(models, t, tried) {
			return true, e.markResumed(t)
		}
		select {
		case <-ctx.Done():
			return false, t
		case <-lt.resume:
			updated, err := e.store.Task(context.Background(), t.ID)
			if err != nil {
				e.logger.Error("reload task after resume", "task", t.ID, "error", err)
				return true, t
			}
			return true, e.markResumed(updated)
		case <-ticker.C:
		}
	}
}

// selectable reports whether the wait can end: the router must be able to
// pick a model, and a forced model that may not switch must additionally be
// reported available again.
func (e *Engine) selectable(models []routing.ModelInfo, t task.Task, tried map[string]bool) bool {
	chosen, err := routing.Select(models, t.EstimatedDifficulty, t.ForcedModel, tried)
	if err != nil {
		return false
	}
	if t.ForcedModel != "" && !t.AllowModelSwitch {
		return chosen.Status == routing.ModelAvailable
	}
	return true
}

// markResumed stores the running transition after a pause.
func (e *Engine) markResumed(t task.Task) task.Task {
	ctx := context.Background()
	if t.State == task.StateRunning {
		return t
	}
	t.State = task.StateRunning
	t.UpdatedAt = e.now()
	if err := e.store.PutTask(ctx, t); err != nil {
		e.logger.Error("store resume transition", "task", t.ID, "error", err)
	}
	return t
}
