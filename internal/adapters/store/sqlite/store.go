// Package sqlite implements the core store port on SQLite with a pure-Go
// driver (no CGO). It is the default store of the server.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Store persists tasks, checkpoints, result bundles and the usage ledger in
// a SQLite file.
type Store struct {
	db *sql.DB
}

// schemaVersion is the current schema version, stored in PRAGMA user_version.
const schemaVersion = 3

// Open opens (creating when needed) the database file and migrates the
// schema. A WAL journal keeps concurrent readers cheap.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("sqlite: create dir: %w", err)
	}
	// Pragmas in the DSN apply to every pooled connection; the driver runs
	// busy_timeout first, so switching to WAL also waits for other processes.
	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	// modernc.org/sqlite allows one writer; serialize writes and bound the
	// connection pool to avoid SQLITE_BUSY under parallel tasks.
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// migrations maps a schema version to the statements that bring an older
// database up to it. Every statement is idempotent.
var migrations = map[int][]string{
	1: {schema},
	2: {usageSchema},
	3: {sharedSchema},
}

// migrate brings the database to schemaVersion step by step.
func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("sqlite: read schema version: %w", err)
	}
	for v := version + 1; v <= schemaVersion; v++ {
		for _, statement := range migrations[v] {
			if _, err := db.Exec(statement); err != nil {
				return fmt.Errorf("sqlite: migration to v%d: %w", v, err)
			}
		}
		if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v)); err != nil {
			return fmt.Errorf("sqlite: set schema version: %w", err)
		}
	}
	return nil
}

// schema creates the base tables when they do not exist (schema v1).
const schema = `
CREATE TABLE IF NOT EXISTS tasks (
	id          TEXT PRIMARY KEY,
	state       TEXT NOT NULL,
	data        TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS checkpoints (
	task_id     TEXT NOT NULL,
	seq         INTEGER NOT NULL,
	data        TEXT NOT NULL,
	PRIMARY KEY (task_id, seq)
);
CREATE TABLE IF NOT EXISTS results (
	task_id     TEXT PRIMARY KEY,
	retain_until TEXT NOT NULL,
	data        TEXT NOT NULL
);
`

// usageSchema creates the append-only usage ledger (schema v2).
const usageSchema = `
CREATE TABLE IF NOT EXISTS usage (
	task_id          TEXT NOT NULL,
	recorded_at      TEXT NOT NULL,
	provider         TEXT NOT NULL,
	model            TEXT NOT NULL,
	input_tokens     INTEGER NOT NULL,
	output_tokens    INTEGER NOT NULL,
	reasoning_tokens INTEGER NOT NULL,
	cache_read       INTEGER NOT NULL,
	cache_write      INTEGER NOT NULL,
	steps            INTEGER NOT NULL,
	cost_usd         REAL NOT NULL,
	duration_seconds REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_task ON usage (task_id);
CREATE INDEX IF NOT EXISTS usage_recorded ON usage (recorded_at);
`

// PutTask creates or replaces the task record.
func (s *Store) PutTask(ctx context.Context, t task.Task) error {
	data, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("sqlite: encode task: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO tasks (id, state, data, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET state=excluded.state, data=excluded.data, updated_at=excluded.updated_at`,
		t.ID, string(t.State), string(data), t.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("sqlite: put task: %w", err)
	}
	return nil
}

// Task returns one task by id.
func (s *Store) Task(ctx context.Context, id string) (task.Task, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM tasks WHERE id = ?`, id).Scan(&data)
	if err == sql.ErrNoRows {
		return task.Task{}, fmt.Errorf("%w: %s", task.ErrTaskNotFound, id)
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("sqlite: get task: %w", err)
	}
	var t task.Task
	if err := json.Unmarshal([]byte(data), &t); err != nil {
		return task.Task{}, fmt.Errorf("sqlite: decode task: %w", err)
	}
	return t, nil
}

// Tasks returns all tasks, optionally filtered by state, newest last.
func (s *Store) Tasks(ctx context.Context, state task.State) ([]task.Task, error) {
	return s.queryTasks(ctx, `SELECT data FROM tasks WHERE ? = '' OR state = ? ORDER BY updated_at ASC, id ASC`,
		string(state), string(state))
}

// RecentTasks returns the last limit submitted tasks, newest first, and how
// many match the filter. Task ids start with their creation time.
func (s *Store) RecentTasks(ctx context.Context, state task.State, limit int) ([]task.Task, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE ? = '' OR state = ?`,
		string(state), string(state)).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("sqlite: count tasks: %w", err)
	}
	tasks, err := s.queryTasks(ctx, `SELECT data FROM tasks WHERE ? = '' OR state = ? ORDER BY id DESC LIMIT ?`,
		string(state), string(state), limit)
	return tasks, total, err
}

// queryTasks decodes the task records a query selects.
func (s *Store) queryTasks(ctx context.Context, query string, args ...any) ([]task.Task, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []task.Task
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("sqlite: scan task: %w", err)
		}
		var t task.Task
		if err := json.Unmarshal([]byte(data), &t); err != nil {
			return nil, fmt.Errorf("sqlite: decode task: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: list tasks: %w", err)
	}
	return out, nil
}
