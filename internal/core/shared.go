package core

import (
	"context"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// SharedState is what the server processes using one store tell each other
// (ADR-0022): who uses each model, which models rest and which tasks must
// stop. No process holds a copy of it.
type SharedState interface {
	// JoinQueue puts a task at the end of a model's queue, leaving any other
	// queue it was in.
	JoinQueue(ctx context.Context, model, taskID string) error
	// QueueAhead counts the tasks that joined the same queue earlier and are
	// still in it.
	QueueAhead(ctx context.Context, taskID string) (int, error)
	// LeaveQueue takes the task out of its queue.
	LeaveQueue(ctx context.Context, taskID string) error
	// QueueSizes counts the tasks in each model's queue, running or waiting.
	QueueSizes(ctx context.Context) (map[string]int, error)

	// RestModels makes every task skip the models until the given time.
	RestModels(ctx context.Context, models []string, until time.Time) error
	// RestingModels returns the models that rest past now, and until when.
	RestingModels(ctx context.Context, now time.Time) (map[string]time.Time, error)
	// WakeModels ends every rest.
	WakeModels(ctx context.Context) error

	// RequestCancel asks the process running the task to stop it.
	RequestCancel(ctx context.Context, taskID string) error
	// CancelRequests returns the tasks asked to stop that are not final.
	CancelRequests(ctx context.Context) (map[string]bool, error)

	// ReplaceTask stores t only while the stored state is still from, and
	// reports whether it did, so two processes never resume the same task.
	ReplaceTask(ctx context.Context, t task.Task, from task.State) (bool, error)

	// TrackRecords counts the tasks that completed and failed since a time,
	// per model and difficulty. Tasks whose error is ignoreError are not
	// counted.
	TrackRecords(ctx context.Context, since time.Time, ignoreError string) (map[string]map[task.Difficulty]routing.TrackRecord, error)
}
