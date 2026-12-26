package core

import (
	"context"
	"slices"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// The bounds of one look at the workspace. A stopping server has little time
// left to record its tasks, so it waits less.
const (
	changeTrackTimeout   = 30 * time.Second
	changeTrackStopLimit = 3 * time.Second
)

// ChangeTracker finds what changed in a workspace while a worker ran,
// including what the worker did through shell commands.
type ChangeTracker interface {
	// Begin remembers the state of the workspace. The function it returns
	// lists what changed since then; it is nil when the workspace cannot be
	// tracked.
	Begin(ctx context.Context, workspace string) (changes func(context.Context) ([]task.FileChange, error), err error)
}

// WithChangeTracker attaches the change tracker.
func WithChangeTracker(tracker ChangeTracker) EngineOption {
	return func(e *Engine) { e.tracker = tracker }
}

// trackChanges starts tracking the workspace of a task. The function it
// returns completes the files a worker reported. Tracking is best effort: a
// failure never affects the task.
func (e *Engine) trackChanges(ctx context.Context, t task.Task) func(reported []task.FileChange) []task.FileChange {
	untracked := func(reported []task.FileChange) []task.FileChange { return reported }
	if e.tracker == nil {
		return untracked
	}
	beginCtx, cancel := context.WithTimeout(ctx, changeTrackTimeout)
	defer cancel()
	changes, err := e.tracker.Begin(beginCtx, t.Workspace)
	if err != nil {
		e.logger.Warn("workspace changes not tracked", "task", t.ID, "error", err)
	}
	if changes == nil {
		return untracked
	}
	return func(reported []task.FileChange) []task.FileChange {
		limit := changeTrackTimeout
		if ctx.Err() != nil {
			limit = changeTrackStopLimit
		}
		endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
		defer cancel()
		found, err := changes(endCtx)
		if err != nil {
			e.logger.Warn("workspace changes not read", "task", t.ID, "error", err)
		}
		return addTracked(reported, found)
	}
}

// addTracked appends the tracked changes the worker's own events do not have.
func addTracked(reported, found []task.FileChange) []task.FileChange {
	merged := slices.Clone(reported)
	for _, c := range found {
		if !slices.ContainsFunc(reported, func(r task.FileChange) bool { return r.Path == c.Path }) {
			merged = append(merged, c)
		}
	}
	return merged
}
