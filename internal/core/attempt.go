package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
