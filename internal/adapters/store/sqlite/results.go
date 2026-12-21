package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// PutCheckpoint records a checkpoint for the task.
func (s *Store) PutCheckpoint(ctx context.Context, taskID string, cp task.Checkpoint) error {
	data, err := cp.Marshal()
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO checkpoints (task_id, seq, data) VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM checkpoints WHERE task_id = ?), ?)`,
		taskID, taskID, string(data))
	if err != nil {
		return fmt.Errorf("sqlite: put checkpoint: %w", err)
	}
	return nil
}

// LatestCheckpoint returns the most recent checkpoint, if any.
func (s *Store) LatestCheckpoint(ctx context.Context, taskID string) (task.Checkpoint, bool, error) {
	var data string
	err := s.db.QueryRowContext(ctx,
		`SELECT data FROM checkpoints WHERE task_id = ? ORDER BY seq DESC LIMIT 1`, taskID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return task.Checkpoint{}, false, nil
	}
	if err != nil {
		return task.Checkpoint{}, false, fmt.Errorf("sqlite: latest checkpoint: %w", err)
	}
	cp, err := task.ParseCheckpoint([]byte(data))
	if err != nil {
		return task.Checkpoint{}, false, err
	}
	return cp, true, nil
}

// PutResult stores the result bundle with its retention deadline.
func (s *Store) PutResult(ctx context.Context, taskID string, bundle task.ResultBundle, retainUntil time.Time) error {
	data, err := json.Marshal(bundle)
	if err != nil {
		return fmt.Errorf("sqlite: encode result: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO results (task_id, retain_until, data) VALUES (?, ?, ?)
		 ON CONFLICT(task_id) DO UPDATE SET retain_until=excluded.retain_until, data=excluded.data`,
		taskID, retainUntil.UTC().Format(time.RFC3339Nano), string(data))
	if err != nil {
		return fmt.Errorf("sqlite: put result: %w", err)
	}
	return nil
}

// Result returns the stored bundle, false when absent or expired.
func (s *Store) Result(ctx context.Context, taskID string) (task.ResultBundle, bool, error) {
	var data, retain string
	err := s.db.QueryRowContext(ctx,
		`SELECT data, retain_until FROM results WHERE task_id = ?`, taskID).Scan(&data, &retain)
	if errors.Is(err, sql.ErrNoRows) {
		return task.ResultBundle{}, false, nil
	}
	if err != nil {
		return task.ResultBundle{}, false, fmt.Errorf("sqlite: get result: %w", err)
	}
	deadline, err := time.Parse(time.RFC3339Nano, retain)
	if err != nil {
		return task.ResultBundle{}, false, fmt.Errorf("sqlite: parse retention: %w", err)
	}
	if time.Now().After(deadline) {
		return task.ResultBundle{}, false, nil
	}
	var bundle task.ResultBundle
	if err := json.Unmarshal([]byte(data), &bundle); err != nil {
		return task.ResultBundle{}, false, fmt.Errorf("sqlite: decode result: %w", err)
	}
	return bundle, true, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}
