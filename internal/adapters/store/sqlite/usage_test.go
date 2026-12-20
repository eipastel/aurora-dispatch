package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// TestMigrationFromLegacy proves the automatic schema migration: a database
// with the v1 tables and no user_version is migrated to v2, keeping its data
// and adding the usage ledger.
func TestMigrationFromLegacy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "aurora.db")
	// Build a legacy v1 database by hand: the old schema, no user_version.
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	_, err = legacy.Exec(schema)
	if err != nil {
		t.Fatalf("legacy schema: %v", err)
	}
	_, err = legacy.Exec(`INSERT INTO tasks (id, state, data, updated_at) VALUES ('t_1', 'completed', '{"id":"t_1","state":"completed"}', '2026-12-19T00:00:00Z')`)
	if err != nil {
		t.Fatalf("legacy insert: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	// Opening migrates and preserves.
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("user_version = %d, %v; want %d", version, err, schemaVersion)
	}
	if _, err := s.Task(context.Background(), "t_1"); err != nil {
		t.Errorf("legacy task lost: %v", err)
	}
	// The usage ledger exists and is empty.
	rows, err := s.TaskUsage(context.Background(), "t_1")
	if err != nil || len(rows) != 0 {
		t.Errorf("usage rows = %v, %v", rows, err)
	}
}

func TestUsageLedgerAndTotals(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	yesterday := now.Add(-24 * time.Hour)
	entries := []struct {
		at time.Time
		u  task.Usage
	}{
		{now, task.Usage{Provider: "p", Model: "a/b", InputTokens: 100, OutputTokens: 10, ReasoningTokens: 5, CacheReadTokens: 7, CacheWriteTokens: 3, Steps: 2, CostUSD: 0.5, DurationSeconds: 1.5}},
		{now.Add(time.Minute), task.Usage{Provider: "p", Model: "a/b", InputTokens: 30, OutputTokens: 4, Steps: 1, CostUSD: 0.2, DurationSeconds: 0.5}},
		{now.Add(time.Minute), task.Usage{Provider: "q", Model: "c/d", InputTokens: 1, Steps: 1, DurationSeconds: 0.2}},
		{yesterday, task.Usage{Provider: "p", Model: "a/b", InputTokens: 500, Steps: 1, CostUSD: 2.0, DurationSeconds: 3}},
	}
	for _, e := range entries {
		if err := s.AddUsage(ctx, "t_1", e.u, e.at); err != nil {
			t.Fatalf("add usage: %v", err)
		}
	}
	perTask, err := s.TaskUsage(ctx, "t_1")
	if err != nil || len(perTask) != 4 {
		t.Fatalf("task usage = %d, %v", len(perTask), err)
	}
	totals, err := s.UsageTotals(ctx, nil, nil, "")
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	if len(totals.ByModel) != 2 {
		t.Fatalf("by model = %d entries, want 2", len(totals.ByModel))
	}
	ab := totals.ByModel[0]
	if ab.Model != "a/b" || ab.InputTokens != 630 || ab.Steps != 4 || ab.CostUSD < 2.69 || ab.CostUSD > 2.71 {
		t.Errorf("a/b totals = %+v", ab)
	}
	if len(totals.ByDay) != 2 {
		t.Fatalf("by day = %d entries, want 2", len(totals.ByDay))
	}
	// The model filter narrows to one model.
	filtered, err := s.UsageTotals(ctx, nil, nil, "c/d")
	if err != nil || len(filtered.ByModel) != 1 || filtered.ByModel[0].Model != "c/d" {
		t.Fatalf("filtered = %+v, %v", filtered, err)
	}
	// The since filter drops yesterday's rows.
	today, err := s.UsageTotals(ctx, &now, nil, "")
	if err != nil {
		t.Fatalf("since filter: %v", err)
	}
	total := 0
	for _, u := range today.ByModel {
		total += int(u.InputTokens)
	}
	if total != 131 {
		t.Errorf("today input total = %d, want 131", total)
	}
}
