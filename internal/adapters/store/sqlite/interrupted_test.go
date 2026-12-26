package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestReplaceTaskLetsOnlyOneProcessResume(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	tk := task.Task{ID: "t_1", State: task.StateInterrupted, Error: "stopped"}
	must(t, a.PutTask(ctx, tk))
	tk.State, tk.Error = task.StateQueued, ""
	first, err := a.ReplaceTask(ctx, tk, task.StateInterrupted)
	must(t, err)
	second, err := b.ReplaceTask(ctx, tk, task.StateInterrupted)
	must(t, err)
	if !first || second {
		t.Errorf("replaced = %v, %v; want only the first", first, second)
	}
	if got, err := b.Task(ctx, "t_1"); err != nil || got.State != task.StateQueued || got.Error != "" {
		t.Errorf("task = %+v, %v", got, err)
	}
}

func TestResumableTaskKeepsItsCheckpointAsLongAsItsResult(t *testing.T) {
	for _, state := range []task.State{task.StateInterrupted, task.StatePartial} {
		t.Run(string(state), func(t *testing.T) { checkCheckpointKept(t, state) })
	}
}

func checkCheckpointKept(t *testing.T, state task.State) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	must(t, s.PutTask(ctx, task.Task{ID: "t_1", State: state}))
	must(t, s.PutCheckpoint(ctx, "t_1", task.Checkpoint{Plan: "p"}))
	must(t, s.PutResult(ctx, "t_1", task.ResultBundle{}, now.Add(time.Hour)))
	for _, step := range []struct {
		after time.Duration
		kept  bool
	}{{0, true}, {2 * time.Hour, false}} {
		must(t, s.PurgeExpired(ctx, now.Add(step.after)))
		if _, ok, err := s.LatestCheckpoint(ctx, "t_1"); err != nil || ok != step.kept {
			t.Errorf("after %s: kept = %v, %v; want %v", step.after, ok, err, step.kept)
		}
	}
}
