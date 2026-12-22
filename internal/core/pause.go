package core

import (
	"context"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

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
func (e *Engine) pauseAndWait(ctx context.Context, lt *liveTask, t task.Task, ls *loopState) (bool, task.Task) {
	ticker := time.NewTicker(e.cfg.ResumePollInterval)
	defer ticker.Stop()
	for {
		models, err := e.cat.snapshot(ctx, e.now())
		if err == nil {
			ls.excluded.refresh(models, e.now())
			if selectable(models, t, ls.excluded) {
				return true, e.markResumed(t)
			}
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
			e.unblock(ctx, updated, ls.excluded)
			return true, e.markResumed(updated)
		case <-ticker.C:
		}
	}
}

// unblock makes an explicit resume effective: the forced model may be tried
// again and, when nothing else can take the task, every limit is forgotten.
func (e *Engine) unblock(ctx context.Context, t task.Task, excluded exclusions) {
	delete(excluded, t.ForcedModel)
	if _, err := e.pickModel(ctx, t, excluded); err != nil {
		clear(excluded)
		if err := e.store.WakeModels(ctx); err != nil {
			e.logger.Error("wake models", "task", t.ID, "error", err)
		}
	}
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
