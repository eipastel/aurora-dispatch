package core

import (
	"context"
	"fmt"
	"time"
)

// enterQueue joins the queue of a model and waits for a turn, honoring ctx
// and the model's max_concurrent. A task has its turn when fewer tasks than
// the bound joined before it, whatever server process runs them. It returns
// the function that leaves the queue.
func (e *Engine) enterQueue(ctx context.Context, model, taskID string) (func(), error) {
	if err := e.store.JoinQueue(ctx, model, taskID); err != nil {
		return nil, fmt.Errorf("join the queue of %s: %w", model, err)
	}
	leave := func() {
		ctx, cancel := finalContext(ctx)
		defer cancel()
		if err := e.store.LeaveQueue(ctx, taskID); err != nil {
			e.logger.Error("leave model queue", "task", taskID, "model", model, "error", err)
		}
	}
	for {
		// Read on every turn: the bound can change while tasks wait.
		limit := e.cat.maxConcurrent(model)
		if limit <= 0 {
			return leave, nil
		}
		ahead, err := e.store.QueueAhead(ctx, taskID)
		if err == nil && ahead < limit {
			return leave, nil
		}
		if err != nil && ctx.Err() == nil {
			e.logger.Error("read model queue", "task", taskID, "model", model, "error", err)
		}
		select {
		case <-ctx.Done():
			leave()
			return nil, ctx.Err()
		case <-time.After(e.cfg.PollInterval):
		}
	}
}
