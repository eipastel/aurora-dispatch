package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestPurgeExpired(t *testing.T) {
	ctx := context.Background()
	s := New()
	now := time.Now()
	for id, state := range map[string]task.State{"t_done": task.StateCompleted, "t_open": task.StateRunning} {
		if err := s.PutTask(ctx, task.Task{ID: id, State: state}); err != nil {
			t.Fatal(err)
		}
		if err := s.PutCheckpoint(ctx, id, task.Checkpoint{Plan: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.PutResult(ctx, "t_done", task.ResultBundle{}, now.Add(time.Hour))
	if err := s.PurgeExpired(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if len(s.results) != 0 {
		t.Errorf("results = %d, want 0", len(s.results))
	}
	if _, ok, _ := s.LatestCheckpoint(ctx, "t_done"); ok {
		t.Error("finished task keeps a checkpoint")
	}
	if _, ok, _ := s.LatestCheckpoint(ctx, "t_open"); !ok {
		t.Error("open task lost its checkpoint")
	}
}

func TestCancelledContextIsRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New().PutTask(ctx, task.Task{ID: "t_1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}
