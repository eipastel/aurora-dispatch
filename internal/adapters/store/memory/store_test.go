package memory

import (
	"context"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func newTask(id string, state task.State) task.Task {
	return task.Task{ID: id, State: state, Workspace: `C:\ws`, CreatedAt: time.Now(), UpdatedAt: time.Now()}
}

func TestTaskCRUD(t *testing.T) {
	ctx := context.Background()
	s := New()
	if _, err := s.Task(ctx, "t_1"); err == nil {
		t.Fatal("unknown id should fail")
	}
	if err := s.PutTask(ctx, newTask("t_1", task.StateQueued)); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := s.Task(ctx, "t_1")
	if err != nil || got.ID != "t_1" {
		t.Fatalf("get: %v, %v", got, err)
	}
	got.State = task.StateRunning
	if err := s.PutTask(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	tasks, err := s.Tasks(ctx, "")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %v, %v", tasks, err)
	}
	tasks, err = s.Tasks(ctx, task.StateCompleted)
	if err != nil || len(tasks) != 0 {
		t.Fatalf("filtered tasks: %v, %v", tasks, err)
	}
}

func TestCheckpoints(t *testing.T) {
	ctx := context.Background()
	s := New()
	if err := s.PutTask(ctx, newTask("t_1", task.StateRunning)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok, _ := s.LatestCheckpoint(ctx, "t_1"); ok {
		t.Fatal("no checkpoint expected")
	}
	cp := task.Checkpoint{Plan: "p", UpdatedAt: time.Now()}
	if err := s.PutCheckpoint(ctx, "t_1", cp); err != nil {
		t.Fatalf("put checkpoint: %v", err)
	}
	if err := s.PutCheckpoint(ctx, "missing", cp); err == nil {
		t.Fatal("checkpoint for unknown task should fail")
	}
	got, ok, err := s.LatestCheckpoint(ctx, "t_1")
	if err != nil || !ok || got.Plan != "p" {
		t.Fatalf("latest checkpoint: %v, %v", got, err)
	}
}

func TestResultsWithRetention(t *testing.T) {
	ctx := context.Background()
	s := New()
	bundle := task.ResultBundle{Summary: "done"}
	if err := s.PutResult(ctx, "t_1", bundle, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("put result: %v", err)
	}
	got, ok, err := s.Result(ctx, "t_1")
	if err != nil || !ok || got.Summary != "done" {
		t.Fatalf("result: %v, %v", got, err)
	}
	if err := s.PutResult(ctx, "t_2", bundle, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("put expired: %v", err)
	}
	if _, ok, _ := s.Result(ctx, "t_2"); ok {
		t.Fatal("expired result should be invisible")
	}
}
