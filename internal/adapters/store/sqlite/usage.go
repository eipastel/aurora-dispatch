package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// AddUsage appends one usage entry to the append-only ledger.
func (s *Store) AddUsage(ctx context.Context, taskID string, u task.Usage, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO usage (task_id, recorded_at, provider, model, input_tokens, output_tokens,
		 reasoning_tokens, cache_read, cache_write, steps, cost_usd, duration_seconds)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		taskID, at.UTC().Format(time.RFC3339Nano), u.Provider, u.Model,
		u.InputTokens, u.OutputTokens, u.ReasoningTokens,
		u.CacheReadTokens, u.CacheWriteTokens, u.Steps, u.CostUSD, u.DurationSeconds)
	if err != nil {
		return fmt.Errorf("sqlite: add usage: %w", err)
	}
	return nil
}

// TaskUsage returns every recorded usage entry of one task, oldest first.
func (s *Store) TaskUsage(ctx context.Context, taskID string) ([]task.Usage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider, model, input_tokens, output_tokens, reasoning_tokens,
		        cache_read, cache_write, steps, cost_usd, duration_seconds
		 FROM usage WHERE task_id = ? ORDER BY recorded_at ASC, rowid ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: task usage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []task.Usage
	for rows.Next() {
		u, err := scanUsage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UsageTotals aggregates the ledger, filtered and grouped. Nil bounds mean
// unbounded.
func (s *Store) UsageTotals(ctx context.Context, from, to *time.Time, model string) (core.UsageTotals, error) {
	where, args := usageFilter(from, to, model)
	totals := core.UsageTotals{ByModel: []task.Usage{}, ByDay: []core.DayUsage{}}
	if err := s.groupBy(ctx,
		`SELECT provider, model, `+usageSum+` FROM usage`+where+` GROUP BY model ORDER BY model`,
		args, func(u task.Usage) {
			totals.ByModel = append(totals.ByModel, u)
		}); err != nil {
		return totals, err
	}
	if err := s.groupBy(ctx,
		`SELECT substr(recorded_at, 1, 10), '' , `+usageSum+` FROM usage`+where+
			` GROUP BY substr(recorded_at, 1, 10) ORDER BY substr(recorded_at, 1, 10)`,
		args, func(u task.Usage) {
			date := u.Provider
			u.Provider = ""
			totals.ByDay = append(totals.ByDay, core.DayUsage{Date: date, Usage: u})
		}); err != nil {
		return totals, err
	}
	return totals, nil
}

// usageSum is the aggregated column list shared by the grouping queries.
const usageSum = `SUM(input_tokens), SUM(output_tokens), SUM(reasoning_tokens),
	SUM(cache_read), SUM(cache_write), SUM(steps), SUM(cost_usd), SUM(duration_seconds)`

// groupBy runs one aggregation query and applies each row through scan.
func (s *Store) groupBy(ctx context.Context, query string, args []any, apply func(task.Usage)) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("sqlite: usage totals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		u, err := scanUsage(rows)
		if err != nil {
			return err
		}
		apply(u)
	}
	return rows.Err()
}

// usageFilter builds the WHERE clause and arguments for the ledger window.
func usageFilter(from, to *time.Time, model string) (string, []any) {
	where := " WHERE 1=1"
	var args []any
	if from != nil {
		where += " AND recorded_at >= ?"
		args = append(args, from.UTC().Format(time.RFC3339Nano))
	}
	if to != nil {
		where += " AND recorded_at <= ?"
		args = append(args, to.UTC().Format(time.RFC3339Nano))
	}
	if model != "" {
		where += " AND model = ?"
		args = append(args, model)
	}
	return where, args
}

// scanUsage scans one usage row in the shared column order.
func scanUsage(rows *sql.Rows) (task.Usage, error) {
	var u task.Usage
	err := rows.Scan(&u.Provider, &u.Model, &u.InputTokens, &u.OutputTokens,
		&u.ReasoningTokens, &u.CacheReadTokens, &u.CacheWriteTokens,
		&u.Steps, &u.CostUSD, &u.DurationSeconds)
	if err != nil {
		return task.Usage{}, fmt.Errorf("sqlite: scan usage: %w", err)
	}
	return u, nil
}
