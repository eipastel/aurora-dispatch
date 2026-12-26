package sqlite

import (
	"context"
	"slices"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// finalTasks selects the ids of the finished tasks; it takes finalStates.
const finalTasks = `SELECT id FROM tasks WHERE state IN (?, ?, ?, ?, ?)`

// resumableTasks selects the tasks that can be resumed and whose result has not expired.
// Their checkpoints are what a resume continues from.
const resumableTasks = `SELECT id FROM tasks WHERE state IN (?, ?) AND id IN (SELECT task_id FROM results)`

var finalStates = []any{string(task.StateCompleted), string(task.StateFailed), string(task.StateCancelled), string(task.StateInterrupted), string(task.StatePartial)}

// PurgeExpired deletes the result bundles whose retention ended before now,
// what finished tasks left behind and the rests that ended.
func (s *Store) PurgeExpired(ctx context.Context, now time.Time) error {
	// julianday, because the stored timestamps do not order as text.
	if err := s.exec(ctx, "purge results", `DELETE FROM results WHERE julianday(retain_until) < julianday(?)`,
		now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	for _, table := range []string{"model_queue", "cancel_requests"} {
		if err := s.exec(ctx, "purge "+table,
			`DELETE FROM `+table+` WHERE task_id IN (`+finalTasks+`)`, finalStates...); err != nil {
			return err
		}
	}
	if err := s.exec(ctx, "purge checkpoints",
		`DELETE FROM checkpoints WHERE task_id IN (`+finalTasks+`) AND task_id NOT IN (`+resumableTasks+`)`,
		append(slices.Clone(finalStates), string(task.StateInterrupted), string(task.StatePartial))...); err != nil {
		return err
	}
	return s.exec(ctx, "purge rests", `DELETE FROM model_rests WHERE until <= ?`, now.UnixNano())
}
