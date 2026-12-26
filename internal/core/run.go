package core

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/handoff"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// attemptState accumulates what happened across the attempts of one task.
type attemptState struct {
	files []task.FileChange
	diffs []string
	docs  []task.Document
	notes []string
	usage []task.Usage
	// message is the last final message of a worker, without its status line.
	message string
}

// loopState carries the attempt-loop memory between cycles.
type loopState struct {
	excluded    exclusions
	brief       string
	lastModel   string
	pauseReason string
	failures    failedAttempts
}

// start launches the goroutine that executes a task. A resumed task brings
// what its earlier attempts left.
func (e *Engine) start(t task.Task, st *attemptState, ls *loopState) {
	ctx, cancel := context.WithCancelCause(context.Background())
	lt := &liveTask{cancel: cancel, resume: make(chan struct{}, 1), done: make(chan struct{})}
	e.mu.Lock()
	e.live[t.ID] = lt
	e.mu.Unlock()
	go func() {
		defer close(lt.done)
		e.execute(ctx, t, lt, st, ls)
	}()
}

// execute runs the task lifecycle to a final state, cleaning up on every
// exit path.
func (e *Engine) execute(ctx context.Context, t task.Task, lt *liveTask, st *attemptState, ls *loopState) {
	defer e.cleanup(t.ID)
	e.run(ctx, t, lt, st, ls)
}

// cleanup removes the run directory and the live handle of a task.
func (e *Engine) cleanup(id string) {
	e.removeRun(id)
	e.mu.Lock()
	delete(e.live, id)
	e.mu.Unlock()
}

// run holds the attempt loop: pick a model, run a worker, handle the
// outcome, hand off on limits.
func (e *Engine) run(ctx context.Context, t task.Task, lt *liveTask, st *attemptState, ls *loopState) {
	runDir, err := e.scratch.Prepare(t.ID)
	if err != nil {
		e.finalizeFailed(ctx, t, st, err.Error())
		return
	}
	e.beat(t.ID)
	for e.step(ctx, lt, &t, st, ls, runDir) {
	}
}

// step runs one cycle of the attempt loop. It returns false when the task
// reached a final state or the context ended; final states are stored here.
func (e *Engine) step(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, runDir string) bool {
	if ctx.Err() != nil {
		e.finalizeStopped(ctx, *t, st)
		return false
	}
	model, err := e.pickModel(ctx, *t, ls.excluded)
	if err != nil {
		return e.resumeFromNoModel(ctx, lt, t, st, ls, err)
	}
	if ls.lastModel != "" && ls.pauseReason != "" && model != ls.lastModel {
		*t = e.recordHandoff(*t, ls.lastModel, model, ls.pauseReason)
		ls.pauseReason = ""
	}
	ls.lastModel = model
	outcome := e.attemptWithCheckpointPolling(ctx, *t, model, runDir, ls.brief)
	if outcome.Usage.Model != "" { // Empty when no worker reported anything.
		e.recordUsage(ctx, (*t).ID, outcome)
		st.usage = append(st.usage, outcome.Usage)
	}
	st.notes = append(st.notes, outcome.Notes...)
	st.files = mergeChanges(st.files, outcome.FilesChanged)
	if outcome.Diff != "" {
		st.diffs = append(st.diffs, outcome.Diff)
	}
	st.docs = mergeDocuments(st.docs, outcome.Documents)
	clean, verdict, reason := splitStatus(outcome.Summary)
	outcome.Summary = clean
	if clean != "" {
		st.message = clean
	}

	switch outcome.Status {
	case OutcomeCompleted:
		switch verdict {
		case verdictBlocked:
			e.finalizeFailed(ctx, *t, st, "the worker reported it was blocked: "+cmp.Or(reason, "no reason given"))
		case verdictIncomplete:
			outcome.Detail = cmp.Or(reason, "the worker did not say what is missing")
			e.finalize(ctx, *t, task.StatePartial, st, outcome)
		default:
			e.finalize(ctx, *t, task.StateCompleted, st, outcome)
		}
		return false
	case OutcomeFailed, OutcomeTimedOut:
		switch {
		case ctx.Err() != nil:
			e.finalizeStopped(ctx, *t, st)
		case outcome.Status == OutcomeTimedOut:
			e.finalizeInterrupted(ctx, *t, st, outcome.Detail+resumeHint)
		case outcome.Stalled:
			return e.handoffStalled(ctx, *t, st, ls, model, outcome)
		case outcome.Transient:
			return e.retryTransient(ctx, *t, st, ls, model, outcome)
		default:
			e.finalizeFailed(ctx, *t, st, outcome.Detail)
		}
		return false
	default: // OutcomeLimitHit
		ls.failures.model = "" // A limit breaks the row of failures.
		return e.resumeFromLimit(ctx, lt, t, st, ls, model, outcome)
	}
}

// resumeFromNoModel parks the task until a model is available or the
// context ends.
func (e *Engine) resumeFromNoModel(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, err error) bool {
	e.logger.Info("task waiting for a model", "task", t.ID, "reason", err.Error())
	cont, updated := e.pauseAndWait(ctx, lt, *t, ls)
	if !cont {
		e.finalizeStopped(ctx, *t, st)
		return false
	}
	*t = updated
	return true
}

// resumeFromLimit records the limit pause, builds the handoff brief and
// parks the task until a model is available or the supervisor resumes it.
func (e *Engine) resumeFromLimit(ctx context.Context, lt *liveTask, t *task.Task, st *attemptState, ls *loopState, model string, outcome Outcome) bool {
	e.restAfterLimit(ctx, model, outcome)
	// Excluded before the pause is published, so a quota that returns right
	// after it is noticed.
	e.exclude(ctx, ls.excluded, model, outcome)
	*t = e.recordLimitPause(*t, model)
	ls.pauseReason = outcome.Detail
	cp, _, _ := e.scratch.ReadCheckpoint((*t).ID)
	ls.brief = buildBrief(*t, cp, model, outcome.Detail, e.now())
	e.logger.Info("task paused by limit", "task", (*t).ID, "model", model)
	cont, updated := e.pauseAndWait(ctx, lt, *t, ls)
	if !cont {
		e.finalizeStopped(ctx, *t, st)
		return false
	}
	*t = updated
	return true
}

// restAfterLimit keeps later tasks away from what just ran out: the model, or
// the whole provider when the account itself hit its usage limit.
func (e *Engine) restAfterLimit(ctx context.Context, model string, outcome Outcome) {
	if outcome.RetrySameModel {
		return
	}
	if provider, _ := splitModelID(model); outcome.AccountLimit && provider != "" {
		cooldown := e.cfg.AccountLimitCooldown
		if cooldown <= 0 {
			cooldown = e.cfg.LimitCooldown
		}
		if cooldown > 0 {
			e.rest(ctx, e.cat.ofProvider(provider), cooldown)
			e.logger.Info("provider account hit its usage limit", "provider", provider, "rests_for", cooldown.String())
			return
		}
	}
	if e.cfg.LimitCooldown > 0 {
		e.rest(ctx, []string{model}, e.cfg.LimitCooldown)
	}
}

// rest keeps the tasks of every server process away from the models.
func (e *Engine) rest(ctx context.Context, models []string, cooldown time.Duration) {
	if err := e.store.RestModels(ctx, models, e.now().Add(cooldown)); err != nil {
		e.logger.Error("store model rest", "models", models, "error", err)
	}
}

// recordUsage appends one attempt's consumption to the ledger.
func (e *Engine) recordUsage(ctx context.Context, taskID string, outcome Outcome) {
	ctx, cancel := finalContext(ctx)
	defer cancel()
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

// mergeDocuments keeps the latest content of every path.
func mergeDocuments(current, added []task.Document) []task.Document {
	merged := slices.Clone(current)
	for _, d := range added {
		if i := slices.IndexFunc(merged, func(m task.Document) bool { return m.Path == d.Path }); i >= 0 {
			merged[i] = d
			continue
		}
		merged = append(merged, d)
	}
	return merged
}

// buildBrief wraps the handoff package so callers stay small.
func buildBrief(t task.Task, cp task.Checkpoint, fromModel, reason string, now time.Time) string {
	return handoff.Build(t, cp, fromModel, reason, now).Text
}
