package core

import (
	"context"
	"fmt"

	"github.com/eipastel/aurora-dispatch/internal/core/handoff"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"time"
)

// attemptState accumulates what happened across the attempts of one task.
type attemptState struct {
	files []task.FileChange
	diffs []string
	usage []task.Usage
}

// loopState carries the attempt-loop memory between cycles.
type loopState struct {
	tried       map[string]bool
	brief       string
	lastModel   string
	pauseReason string
}

// start launches the goroutine that executes a task.
func (e *Engine) start(t task.Task) {
	ctx, cancel := context.WithCancel(context.Background())
	lt := &liveTask{cancel: cancel, resume: make(chan struct{}, 1), done: make(chan struct{})}
	e.mu.Lock()
	e.live[t.ID] = lt
	e.mu.Unlock()
	go func() {
		defer close(lt.done)
		e.execute(ctx, t, lt)
	}()
}

// execute runs the task lifecycle to a final state, cleaning up on every
// exit path.
func (e *Engine) execute(ctx context.Context, t task.Task, lt *liveTask) {
	defer e.cleanup(t.ID)
	e.run(ctx, t, lt)
}

// cleanup removes the run directory and the live handle of a task.
func (e *Engine) cleanup(id string) {
	if err := e.scratch.Cleanup(id); err != nil {
		e.logger.Error("scratch cleanup failed", "task", id, "error", err)
	}
	e.mu.Lock()
	delete(e.live, id)
	e.mu.Unlock()
}

// run holds the attempt loop: pick a model, run a worker, handle the
// outcome, hand off on limits.
func (e *Engine) run(ctx context.Context, t task.Task, lt *liveTask) {
	st := &attemptState{}
	runDir, err := e.scratch.Prepare(t.ID)
	if err != nil {
		e.finalizeFailed(ctx, t, st, err.Error())
		return
	}
	ls := &loopState{tried: make(map[string]bool)}
	for e.step(ctx, lt, &t, st, ls, runDir) {
	}
}

// step runs one cycle of the attempt loop. It returns false when the task
// reached a final state or the context ended; final states are stored here.
func (e *Engine) step(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, runDir string) bool {
	if ctx.Err() != nil {
		e.finalizeCancelled(ctx, *t, st)
		return false
	}
	model, err := e.pickModel(ctx, *t, ls.tried)
	if err != nil {
		return e.resumeFromNoModel(ctx, lt, t, st, ls, err)
	}
	if ls.lastModel != "" && ls.pauseReason != "" && model != ls.lastModel {
		*t = e.recordHandoff(*t, ls.lastModel, model, ls.pauseReason)
		ls.pauseReason = ""
	}
	ls.lastModel = model
	outcome := e.attemptWithCheckpointPolling(ctx, *t, model, runDir, ls.brief)
	e.recordUsage(ctx, (*t).ID, outcome)
	st.usage = append(st.usage, outcome.Usage)
	st.files = mergeChanges(st.files, outcome.FilesChanged)
	if outcome.Diff != "" {
		st.diffs = append(st.diffs, outcome.Diff)
	}

	switch outcome.Status {
	case OutcomeCompleted:
		clean, incomplete, reason := splitStatus(outcome.Summary)
		outcome.Summary = clean
		if incomplete {
			detail := "the worker reported it could not finish the task"
			if reason != "" {
				detail += ": " + reason
			}
			e.finalizeFailed(ctx, *t, st, detail)
			return false
		}
		e.finalize(ctx, *t, task.StateCompleted, st, outcome)
		return false
	case OutcomeFailed:
		if ctx.Err() != nil {
			e.finalizeCancelled(ctx, *t, st)
			return false
		}
		e.finalizeFailed(ctx, *t, st, outcome.Detail)
		return false
	default: // OutcomeLimitHit
		return e.resumeFromLimit(ctx, lt, t, st, ls, model, outcome)
	}
}

// resumeFromNoModel parks the task until a model is available or the
// context ends.
func (e *Engine) resumeFromNoModel(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, err error) bool {
	cont, updated := e.pauseAndWait(ctx, lt, *t, ls.tried, modelUnavailableReason(err))
	if !cont {
		e.finalizeCancelled(ctx, *t, st)
		return false
	}
	*t = updated
	return true
}

// resumeFromLimit records the limit pause, builds the handoff brief and
// parks the task until a model is available or the supervisor resumes it.
func (e *Engine) resumeFromLimit(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, model string, outcome Outcome) bool {
	*t = e.recordLimitPause(*t, model)
	e.restAfterLimit(model, outcome)
	ls.pauseReason = outcome.Detail
	cp, _, _ := e.scratch.ReadCheckpoint((*t).ID)
	ls.brief = buildBrief(*t, cp, model, outcome.Detail, e.now())
	if !outcome.RetrySameModel {
		ls.tried = triedFor(*t, model, ls.tried)
	}
	e.logger.Info("task paused by limit", "task", (*t).ID, "model", model)
	cont, updated := e.pauseAndWait(ctx, lt, *t, ls.tried, outcome.Detail)
	if !cont {
		e.finalizeCancelled(ctx, *t, st)
		return false
	}
	*t = updated
	return true
}

// restAfterLimit keeps later tasks away from what just ran out: the model, or
// the whole provider when the account itself hit its usage limit.
func (e *Engine) restAfterLimit(model string, outcome Outcome) {
	if outcome.RetrySameModel {
		return
	}
	if provider, _ := splitModelID(model); outcome.AccountLimit && provider != "" {
		cooldown := e.cfg.AccountLimitCooldown
		if cooldown <= 0 {
			cooldown = e.cfg.LimitCooldown
		}
		if cooldown > 0 {
			e.cat.restProvider(provider, e.now().Add(cooldown))
			e.logger.Info("provider account hit its usage limit", "provider", provider, "rests_for", cooldown.String())
			return
		}
	}
	if e.cfg.LimitCooldown > 0 {
		e.cat.rest(model, e.now().Add(e.cfg.LimitCooldown))
	}
}

// recordUsage appends one attempt's consumption to the ledger.
func (e *Engine) recordUsage(ctx context.Context, taskID string, outcome Outcome) {
	if err := e.store.AddUsage(ctx, taskID, outcome.Usage, e.now()); err != nil {
		e.logger.Error("record usage failed", "task", taskID, "error", err)
	}
}

// mergeChanges folds new file changes into the accumulated list, keeping the
// last kind per path.
func mergeChanges(current []task.FileChange, added []task.FileChange) []task.FileChange {
	merged := make([]task.FileChange, 0, len(current)+len(added))
	merged = append(merged, current...)
	for _, c := range added {
		replaced := false
		for i := range merged {
			if merged[i].Path == c.Path {
				merged[i] = c
				replaced = true
				break
			}
		}
		if !replaced {
			merged = append(merged, c)
		}
	}
	return merged
}

// triedFor decides which models are excluded after a limit hit. A forced
// model without switching is retried after its quota resets, so it is not
// excluded.
func triedFor(t task.Task, hit string, tried map[string]bool) map[string]bool {
	if t.ForcedModel == hit && !t.AllowModelSwitch {
		return tried
	}
	next := make(map[string]bool, len(tried)+1)
	for id := range tried {
		next[id] = true
	}
	next[hit] = true
	return next
}

// pickModel selects the model for the next attempt.
func (e *Engine) pickModel(ctx context.Context, t task.Task, tried map[string]bool) (string, error) {
	models, err := e.cat.snapshot(ctx, e.now())
	if err != nil {
		return "", err
	}
	chosen, err := routing.Select(models, t.EstimatedDifficulty, t.ForcedModel, tried)
	if err != nil {
		return "", err
	}
	// A forced model is never run while its account is capped: the task
	// waits for it, or moves to another model when switching is allowed.
	if t.ForcedModel != "" && chosen.Status == routing.ModelCapped {
		if !t.AllowModelSwitch {
			return "", fmt.Errorf("%w: %s is %s", routing.ErrNoModel, chosen.ID, chosen.Status)
		}
		if chosen, err = routing.Select(models, t.EstimatedDifficulty, "", tried); err != nil {
			return "", err
		}
	}
	return chosen.ID, nil
}

// modelUnavailableReason renders a pause reason from a selection error.
func modelUnavailableReason(err error) string {
	return fmt.Sprintf("no model available: %v", err)
}

// buildBrief wraps the handoff package so callers stay small.
func buildBrief(t task.Task, cp task.Checkpoint, fromModel, reason string, now time.Time) string {
	return handoff.Build(t, cp, fromModel, reason, now).Text
}
