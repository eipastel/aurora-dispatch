package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// openStore opens a fresh store in a temp directory.
func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "aurora.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestTaskRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	want := task.Task{
		ID:                  "t_1",
		Title:               "title with ünïcode",
		Instructions:        "line1\nline2",
		Workspace:           `C:\ws`,
		Outputs:             []task.OutputKind{task.OutputCode, task.OutputDocs},
		DifficultyHint:      task.DifficultyEasy,
		EstimatedDifficulty: task.DifficultyMedium,
		ForcedModel:         "a/b",
		AllowModelSwitch:    false,
		ProtectedPaths:      []string{".env"},
		Deliverables:        []string{"out.txt"},
		State:               task.StateRunning,
		Model:               "a/b",
		HandoffCount:        1,
		Handoffs: []task.HandoffRecord{{
			FromModel: "x/y", ToModel: "a/b", Reason: "limit",
			At: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
		}},
		CreatedAt: time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	}
	if err := s.PutTask(ctx, want); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := s.Task(ctx, "t_1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != want.Title || got.State != want.State || got.HandoffCount != 1 {
		t.Errorf("round trip mismatch: %+v", got)
	}
	if len(got.Handoffs) != 1 || !got.Handoffs[0].At.Equal(want.Handoffs[0].At) {
		t.Errorf("handoffs mismatch: %+v", got.Handoffs)
	}
	if len(got.Outputs) != 2 || got.Outputs[0] != task.OutputCode {
		t.Errorf("outputs mismatch: %+v", got.Outputs)
	}
	if _, err := s.Task(ctx, "missing"); err == nil {
		t.Error("unknown id should fail")
	}
}

func TestTasksFilter(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	for _, id := range []string{"t_1", "t_2", "t_3"} {
		if err := s.PutTask(ctx, task.Task{ID: id, State: task.StateQueued}); err != nil {
			t.Fatalf("put: %v", err)
		}
	}
	t2 := task.Task{ID: "t_2", State: task.StateCompleted}
	if err := s.PutTask(ctx, t2); err != nil {
		t.Fatalf("put: %v", err)
	}
	all, err := s.Tasks(ctx, "")
	if err != nil || len(all) != 3 {
		t.Fatalf("all: %v, %v", all, err)
	}
	done, err := s.Tasks(ctx, task.StateCompleted)
	if err != nil || len(done) != 1 || done[0].ID != "t_2" {
		t.Fatalf("filtered: %v, %v", done, err)
	}
}

func TestCheckpoints(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.PutTask(ctx, task.Task{ID: "t_1", State: task.StateRunning}); err != nil {
		t.Fatalf("put: %v", err)
	}
	first := task.Checkpoint{Plan: "step one", UpdatedAt: time.Now()}
	second := task.Checkpoint{Plan: "step two", UpdatedAt: time.Now().Add(time.Second)}
	if err := s.PutCheckpoint(ctx, "t_1", first); err != nil {
		t.Fatalf("put cp: %v", err)
	}
	if err := s.PutCheckpoint(ctx, "t_1", second); err != nil {
		t.Fatalf("put cp: %v", err)
	}
	got, ok, err := s.LatestCheckpoint(ctx, "t_1")
	if err != nil || !ok {
		t.Fatalf("latest: %v, %v", ok, err)
	}
	if got.Plan != "step two" {
		t.Errorf("latest = %q, want step two", got.Plan)
	}
	if _, ok, _ := s.LatestCheckpoint(ctx, "missing"); ok {
		t.Error("no checkpoint expected for unknown task")
	}
}

func TestResults(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	bundle := task.ResultBundle{
		Summary:      "done",
		FilesChanged: []task.FileChange{{Path: "a.txt", Change: "added"}},
		Usage:        []task.Usage{{Model: "a/b", InputTokens: 10, OutputTokens: 5, DurationSeconds: 1.5}},
	}
	if err := s.PutResult(ctx, "t_1", bundle, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("put result: %v", err)
	}
	got, ok, err := s.Result(ctx, "t_1")
	if err != nil || !ok {
		t.Fatalf("result: %v, %v", ok, err)
	}
	if got.Summary != "done" || len(got.FilesChanged) != 1 || got.Usage[0].DurationSeconds != 1.5 {
		t.Errorf("bundle mismatch: %+v", got)
	}
	if err := s.PutResult(ctx, "t_2", bundle, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("put expired: %v", err)
	}
	if _, ok, _ := s.Result(ctx, "t_2"); ok {
		t.Error("expired result should be invisible")
	}
	if _, ok, _ := s.Result(ctx, "missing"); ok {
		t.Error("absent result should be invisible")
	}
}
