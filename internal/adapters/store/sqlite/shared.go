package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// sharedSchema creates what the server processes tell each other (schema v3,
// ADR-0022). The times are Unix nanoseconds.
const sharedSchema = `
CREATE TABLE IF NOT EXISTS model_queue (
	seq     INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL UNIQUE,
	model   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS model_queue_model ON model_queue (model, seq);
CREATE TABLE IF NOT EXISTS model_rests (
	model TEXT PRIMARY KEY,
	until INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS cancel_requests (
	task_id TEXT PRIMARY KEY
);
CREATE INDEX IF NOT EXISTS tasks_updated ON tasks (updated_at);
`

// JoinQueue puts a task at the end of a model's queue.
func (s *Store) JoinQueue(ctx context.Context, model, taskID string) error {
	// REPLACE drops the old row, so the task gets a new, last position.
	return s.exec(ctx, "join queue", `REPLACE INTO model_queue (task_id, model) VALUES (?, ?)`, taskID, model)
}

// QueueAhead counts the tasks that joined the same queue earlier.
func (s *Store) QueueAhead(ctx context.Context, taskID string) (int, error) {
	var ahead int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM model_queue me JOIN model_queue other
		 ON other.model = me.model AND other.seq < me.seq WHERE me.task_id = ?`, taskID).Scan(&ahead)
	if err != nil {
		return 0, fmt.Errorf("sqlite: queue position: %w", err)
	}
	return ahead, nil
}

// LeaveQueue takes the task out of its queue.
func (s *Store) LeaveQueue(ctx context.Context, taskID string) error {
	return s.exec(ctx, "leave queue", `DELETE FROM model_queue WHERE task_id = ?`, taskID)
}

// QueueSizes counts the tasks in each model's queue.
func (s *Store) QueueSizes(ctx context.Context) (map[string]int, error) {
	sizes := make(map[string]int)
	err := s.each(ctx, func(rows *sql.Rows) error {
		var model string
		var size int
		if err := rows.Scan(&model, &size); err != nil {
			return err
		}
		sizes[model] = size
		return nil
	}, `SELECT model, COUNT(*) FROM model_queue GROUP BY model`)
	return sizes, err
}

// RestModels makes every task skip the models until the given time.
func (s *Store) RestModels(ctx context.Context, models []string, until time.Time) error {
	for _, model := range models {
		if err := s.exec(ctx, "rest model", `REPLACE INTO model_rests (model, until) VALUES (?, ?)`,
			model, until.UnixNano()); err != nil {
			return err
		}
	}
	return nil
}

// RestingModels returns the models that rest past now, and until when.
func (s *Store) RestingModels(ctx context.Context, now time.Time) (map[string]time.Time, error) {
	resting := make(map[string]time.Time)
	err := s.each(ctx, func(rows *sql.Rows) error {
		var model string
		var until int64
		if err := rows.Scan(&model, &until); err != nil {
			return err
		}
		resting[model] = time.Unix(0, until)
		return nil
	}, `SELECT model, until FROM model_rests WHERE until > ?`, now.UnixNano())
	return resting, err
}

// WakeModels ends every rest.
func (s *Store) WakeModels(ctx context.Context) error {
	return s.exec(ctx, "wake models", `DELETE FROM model_rests`)
}

// RequestCancel asks the process running the task to stop it.
func (s *Store) RequestCancel(ctx context.Context, taskID string) error {
	return s.exec(ctx, "request cancel", `INSERT OR IGNORE INTO cancel_requests (task_id) VALUES (?)`, taskID)
}

// CancelRequests returns the tasks asked to stop that are not final.
func (s *Store) CancelRequests(ctx context.Context) (map[string]bool, error) {
	requested := make(map[string]bool)
	err := s.each(ctx, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		requested[id] = true
		return nil
	}, `SELECT task_id FROM cancel_requests WHERE task_id NOT IN (`+finalTasks+`)`, finalStates...)
	return requested, err
}

// ReplaceTask stores t only while the stored state is still from.
func (s *Store) ReplaceTask(ctx context.Context, t task.Task, from task.State) (bool, error) {
	data, err := json.Marshal(t)
	if err != nil {
		return false, fmt.Errorf("sqlite: encode task: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET state = ?, data = ?, updated_at = ? WHERE id = ? AND state = ?`,
		string(t.State), string(data), t.UpdatedAt.UTC().Format(time.RFC3339Nano), t.ID, string(from))
	if err != nil {
		return false, fmt.Errorf("sqlite: replace task: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// TrackRecords counts the tasks that completed and failed since a time.
func (s *Store) TrackRecords(ctx context.Context, since time.Time, ignoreError string) (map[string]map[task.Difficulty]routing.TrackRecord, error) {
	records := make(map[string]map[task.Difficulty]routing.TrackRecord)
	err := s.each(ctx, func(rows *sql.Rows) error {
		var model, difficulty string
		var r routing.TrackRecord
		if err := rows.Scan(&model, &difficulty, &r.Completed, &r.Failed); err != nil {
			return err
		}
		if records[model] == nil {
			records[model] = make(map[task.Difficulty]routing.TrackRecord)
		}
		records[model][task.Difficulty(difficulty)] = r
		return nil
	}, `SELECT COALESCE(json_extract(data, '$.Model'), '') AS model,
		COALESCE(json_extract(data, '$.EstimatedDifficulty'), '') AS difficulty,
		SUM(state = ?), SUM(state = ?) FROM tasks
		WHERE state IN (?, ?) AND updated_at >= ? AND COALESCE(json_extract(data, '$.Error'), '') <> ?
		GROUP BY model, difficulty`,
		string(task.StateCompleted), string(task.StateFailed), string(task.StateCompleted), string(task.StateFailed),
		since.UTC().Format(time.RFC3339Nano), ignoreError)
	return records, err
}

// exec runs one statement, naming the operation in its error.
func (s *Store) exec(ctx context.Context, operation, statement string, args ...any) error {
	if _, err := s.db.ExecContext(ctx, statement, args...); err != nil {
		return fmt.Errorf("sqlite: %s: %w", operation, err)
	}
	return nil
}

// each calls scan for every row of a query.
func (s *Store) each(ctx context.Context, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("sqlite: read shared state: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("sqlite: scan shared state: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlite: read shared state: %w", err)
	}
	return nil
}
