package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// PurgeExpired deletes the result bundles whose retention ended before now
// and the checkpoints of finished tasks.
func (s *Store) PurgeExpired(ctx context.Context, now time.Time) error {
	// julianday, because the stored timestamps do not order as text.
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM results WHERE julianday(retain_until) < julianday(?)`,
		now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("sqlite: purge results: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM checkpoints WHERE task_id IN (SELECT id FROM tasks WHERE state IN (?, ?, ?))`,
		string(task.StateCompleted), string(task.StateFailed), string(task.StateCancelled)); err != nil {
		return fmt.Errorf("sqlite: purge checkpoints: %w", err)
	}
	return nil
}
