package core

import (
	"context"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

const (
	// cancelPollInterval is how often a process looks for cancel requests of
	// other processes.
	cancelPollInterval = time.Second
	// cancelWait is how long Cancel waits for another process to obey.
	cancelWait = 15 * time.Second
)

// cancelElsewhere asks the server process that runs the task to stop it. When
// that process is gone, maintenance marks the task cancelled instead.
func (e *Engine) cancelElsewhere(ctx context.Context, id string) (task.Task, error) {
	if err := e.store.RequestCancel(ctx, id); err != nil {
		return task.Task{}, err
	}
	timeout := time.NewTimer(cancelWait)
	defer timeout.Stop()
	for {
		t, err := e.store.Task(ctx, id)
		if err != nil || t.State.Final() {
			return t, err
		}
		select {
		case <-ctx.Done():
			return task.Task{}, ctx.Err()
		case <-timeout.C:
			return t, nil
		case <-time.After(e.cfg.PollInterval):
		}
	}
}

// obeyCancelRequests stops the tasks of this process that another one asked
// to cancel.
func (e *Engine) obeyCancelRequests() {
	ids := e.liveIDs()
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), finalWriteTimeout)
	defer cancel()
	requested, err := e.store.CancelRequests(ctx)
	if err != nil {
		e.logger.Error("read cancel requests", "error", err)
		return
	}
	for _, id := range ids {
		if lt, ok := e.liveTask(id); ok && requested[id] {
			lt.cancel(nil)
		}
	}
}
