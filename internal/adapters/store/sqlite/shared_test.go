package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Every pooled connection must wait for other processes, not only the first.
func TestEveryConnectionHasABusyTimeout(t *testing.T) {
	s := openStore(t)
	s.db.SetMaxIdleConns(0) // The next query opens a new connection.
	var millis int
	if err := s.db.QueryRow(`PRAGMA busy_timeout`).Scan(&millis); err != nil {
		t.Fatal(err)
	}
	if millis != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", millis)
	}
}

func TestResultReportsReadErrors(t *testing.T) {
	s := openStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Result(ctx, "t_1"); err == nil {
		t.Fatal("a failed read must not look like an absent result")
	}
	if _, ok, err := s.Result(context.Background(), "t_1"); ok || err != nil {
		t.Fatalf("absent result = %v, %v", ok, err)
	}
}

func TestPurgeExpired(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	// A whole second against a fraction of one: text order would be wrong.
	now := time.Date(2026, 12, 21, 10, 0, 0, 500_000_000, time.UTC)
	deadlines := map[string]time.Time{"t_old": now.Truncate(time.Second), "t_new": now.Add(time.Hour)}
	states := map[string]task.State{"t_old": task.StateFailed, "t_new": task.StateRunning}
	for id, deadline := range deadlines {
		if err := s.PutTask(ctx, task.Task{ID: id, State: states[id]}); err != nil {
			t.Fatal(err)
		}
		if err := s.PutCheckpoint(ctx, id, task.Checkpoint{Plan: "p"}); err != nil {
			t.Fatal(err)
		}
		if err := s.PutResult(ctx, id, task.ResultBundle{}, deadline); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PurgeExpired(ctx, now); err != nil {
		t.Fatalf("purge: %v", err)
	}
	var kept string
	if err := s.db.QueryRow(`SELECT group_concat(task_id) FROM results`).Scan(&kept); err != nil || kept != "t_new" {
		t.Errorf("results = %q, %v", kept, err)
	}
	if err := s.db.QueryRow(`SELECT group_concat(task_id) FROM checkpoints`).Scan(&kept); err != nil || kept != "t_new" {
		t.Errorf("checkpoints = %q, %v", kept, err)
	}
}
