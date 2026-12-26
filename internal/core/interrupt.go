package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// errServerStopped is the cancellation cause of a task whose server process
// is shutting down, as opposed to one the supervisor cancelled.
var errServerStopped = errors.New("the server process stopped")

// resumeHint ends the error of every interrupted task. What stands before
// its semicolon is the reason, which the next worker is told.
const resumeHint = "; call resume_task to continue from the last checkpoint"

// interruptedDetail is the error of a task whose server process stopped.
const interruptedDetail = "the aurora-dispatch server process that ran this task stopped before finishing it, " +
	"probably because its agent session was closed" + resumeHint

// finalizeStopped ends a task whose context was cancelled, by the supervisor
// or by the shutdown of this process.
func (e *Engine) finalizeStopped(ctx context.Context, t task.Task, st *attemptState) {
	if errors.Is(context.Cause(ctx), errServerStopped) {
		e.finalizeInterrupted(ctx, t, st, interruptedDetail)
		return
	}
	e.finalizeCancelled(ctx, t, st)
}

// finalizeInterrupted stores the interrupted state (ADR-0024, ADR-0027).
func (e *Engine) finalizeInterrupted(ctx context.Context, t task.Task, st *attemptState, detail string) {
	e.finalize(ctx, t, task.StateInterrupted, st, Outcome{
		Status:  OutcomeFailed,
		Summary: "The task was interrupted: " + detail + ". The worker's changes remain in the workspace." + st.lastMessage(),
		Detail:  detail,
	})
}

// keepCheckpoint stores the newest checkpoint of a task that can be resumed
// before its run directory goes.
func (e *Engine) keepCheckpoint(ctx context.Context, id string) {
	cp, ok, err := e.scratch.ReadCheckpoint(id)
	if err == nil && ok {
		err = e.store.PutCheckpoint(ctx, id, cp)
	}
	if err != nil {
		e.logger.Error("keep checkpoint of resumable task", "task", id, "error", err)
	}
}

// earlierAttempts returns what a task did before it stopped, as far
// as it is known.
func (e *Engine) earlierAttempts(ctx context.Context, id string) (*attemptState, error) {
	usage, err := e.store.TaskUsage(ctx, id)
	if err != nil {
		return nil, err
	}
	bundle, _, err := e.store.Result(ctx, id)
	if err != nil {
		return nil, err
	}
	st := &attemptState{files: bundle.FilesChanged, docs: bundle.Documents, usage: usage}
	if bundle.Diff != "" {
		st.diffs = []string{bundle.Diff}
	}
	return st, nil
}

// restart runs an interrupted or partly done task again in this process, from its last
// checkpoint.
func (e *Engine) restart(ctx context.Context, t task.Task, model string, allowSwitch *bool) error {
	if err := e.checkWorkspace(t.Workspace); err != nil {
		return err
	}
	st, err := e.earlierAttempts(ctx, t.ID)
	if err != nil {
		return err
	}
	cp, _, err := e.store.LatestCheckpoint(ctx, t.ID)
	if err != nil {
		return err
	}
	from := t.State
	reason := stopReason(t)
	ls := &loopState{
		excluded: exclusions{}, brief: buildBrief(t, cp, t.Model, reason, e.now()),
		lastModel: t.Model, pauseReason: reason,
	}
	if model != "" {
		t.ForcedModel = model
	}
	if allowSwitch != nil {
		t.AllowModelSwitch = *allowSwitch
	}
	t.State, t.Error, t.UpdatedAt = task.StateQueued, "", e.now()
	won, err := e.store.ReplaceTask(ctx, t, from)
	if err != nil {
		return err
	}
	if !won {
		return fmt.Errorf("%w: %s was already resumed", task.ErrInvalidState, t.ID)
	}
	e.start(t, st, ls)
	e.logger.Info("task resumed", "task", t.ID, "from", string(from))
	return nil
}

// stopReason tells the next worker why the last one stopped.
func stopReason(t task.Task) string {
	if t.State == task.StatePartial {
		return "it finished and reported this as missing: " + t.Error
	}
	reason, _, _ := strings.Cut(t.Error, ";")
	return reason
}
