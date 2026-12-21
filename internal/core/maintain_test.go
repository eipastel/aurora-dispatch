package core_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// server builds an engine standing for one server process over shared state.
func server(t *testing.T, store core.Store, base string, beat time.Duration, opts ...core.EngineOption) *core.Engine {
	t.Helper()
	cfg := testCfg()
	cfg.HeartbeatInterval = beat
	return startEngine(t, cfg, store, base, runnerfake.New(slowScript()),
		fake.New(fake.Simple("cheap/a", "trivial", "critical")), opts...)
}

// maintain runs n maintenance passes, pausing between them.
func maintain(t *testing.T, e *core.Engine, n int, pause time.Duration) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := e.Maintain(context.Background()); err != nil {
			t.Fatalf("maintain: %v", err)
		}
		time.Sleep(pause)
	}
}

func stateOf(t *testing.T, store core.Store, id string) task.State {
	t.Helper()
	got, err := store.Task(context.Background(), id)
	if err != nil {
		t.Fatalf("task %s: %v", id, err)
	}
	return got.State
}

func TestMaintainFailsTheTaskOfAStoppedServer(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	// An owner that never beats again stands for a dead process.
	owner := server(t, store, base, time.Hour)
	tk := submit(t, owner, nil)
	waitState(t, owner, tk.ID, task.StateRunning)
	other := server(t, store, base, time.Hour)
	eventually(t, time.Second, func() bool {
		runs, err := scratch.New(base).Runs()
		return err == nil && len(runs) == 1 && runs[0].Heartbeat != ""
	})

	maintain(t, other, 3, 0)
	if got := stateOf(t, store, tk.ID); got != task.StateRunning {
		t.Fatalf("state after 3 passes = %s, want running", got)
	}
	maintain(t, other, 1, 0)
	got, err := other.Get(context.Background(), tk.ID)
	if err != nil || got.State != task.StateFailed || !strings.Contains(got.Error, "stopped") {
		t.Fatalf("task = %s %q %v", got.State, got.Error, err)
	}
	if _, err := os.Stat(filepath.Join(base, tk.ID)); !os.IsNotExist(err) {
		t.Error("run directory should be removed")
	}
	if _, err := other.Result(context.Background(), tk.ID); err != nil {
		t.Errorf("result: %v", err)
	}
}

func TestMaintainKeepsLiveRuns(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	owner := server(t, store, base, 5*time.Millisecond)
	beating := submit(t, owner, nil)
	waitState(t, owner, beating.ID, task.StateRunning)
	maintain(t, server(t, store, base, time.Hour), 8, 40*time.Millisecond)
	if got := stateOf(t, store, beating.ID); got != task.StateRunning {
		t.Errorf("live task of another server = %s", got)
	}

	silent := server(t, store, base, time.Hour)
	own := submit(t, silent, nil)
	waitState(t, silent, own.ID, task.StateRunning)
	maintain(t, silent, 6, 0)
	if got := stateOf(t, store, own.ID); got != task.StateRunning {
		t.Errorf("own task = %s", got)
	}
}

// Runs and tasks without a heartbeat, left by older versions or a crash
// before the run directory existed, are stale only after a day.
func TestMaintainWaitsADayWithoutHeartbeat(t *testing.T) {
	ctx := context.Background()
	store, base := memory.New(), runsDir(t)
	clock := &stepClock{now: time.Now()}
	e := server(t, store, base, time.Hour, core.WithClock(clock.Now))
	states := map[string]task.State{
		"t_queued": task.StateQueued, "t_paused": task.StatePausedByLimit,
		"t_running": task.StateRunning, "t_done": task.StateCompleted,
	}
	for id, state := range states {
		if err := store.PutTask(ctx, task.Task{ID: id, State: state, UpdatedAt: clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"t_running", "t_done", "t_unknown"} {
		if _, err := scratch.New(base).Prepare(id); err != nil {
			t.Fatal(err)
		}
	}
	maintain(t, e, 5, 0)
	for id, want := range states {
		if got := stateOf(t, store, id); got != want {
			t.Fatalf("fresh %s = %s", id, got)
		}
	}
	clock.Advance(25 * time.Hour)
	maintain(t, e, 1, 0)
	for _, id := range []string{"t_queued", "t_paused", "t_running"} {
		if got := stateOf(t, store, id); got != task.StateFailed {
			t.Errorf("%s = %s, want failed", id, got)
		}
	}
	if got := stateOf(t, store, "t_done"); got != task.StateCompleted {
		t.Errorf("final state overwritten: %s", got)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Errorf("run directories left: %v %v", entries, err)
	}
}

func TestCancelOfAnotherServersTaskSaysSo(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	owner := server(t, store, base, time.Hour)
	tk := submit(t, owner, nil)
	waitState(t, owner, tk.ID, task.StateRunning)
	_, err := server(t, store, base, time.Hour).Cancel(context.Background(), tk.ID)
	if task.CodeOf(err) != "invalid_state" || !strings.Contains(err.Error(), "another aurora-dispatch server") {
		t.Fatalf("err = %v", err)
	}
}

// countingStore counts the checkpoint lookups.
type countingStore struct {
	*memory.Store
	lookups atomic.Int64
}

// LatestCheckpoint implements core.Store.
func (s *countingStore) LatestCheckpoint(ctx context.Context, id string) (task.Checkpoint, bool, error) {
	s.lookups.Add(1)
	return s.Store.LatestCheckpoint(ctx, id)
}

// A finished task keeps its progress line after its checkpoints are purged,
// and listing it costs no checkpoint query.
func TestFinishedTasksKeepProgressWithoutCheckpoints(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{Store: memory.New()}
	runner := runnerfake.New(runnerfake.Script{
		Outcome:    core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
		Checkpoint: &task.Checkpoint{Plan: "the plan", UpdatedAt: time.Now()},
	})
	e := startEngine(t, testCfg(), store, runsDir(t), runner, fake.New(fake.Simple("cheap/a", "trivial", "critical")))
	tk := submit(t, e, nil)
	finishSoon(t, e, tk.ID)
	maintain(t, e, 1, 0)
	if _, ok, _ := store.Store.LatestCheckpoint(ctx, tk.ID); ok {
		t.Error("checkpoints of a finished task should be purged")
	}
	store.lookups.Store(0)
	tasks, err := e.List(ctx, "")
	if err != nil || len(tasks) != 1 || tasks[0].Progress != "the plan" {
		t.Fatalf("list = %+v, %v", tasks, err)
	}
	if n := store.lookups.Load(); n != 0 {
		t.Errorf("checkpoint lookups = %d, want 0", n)
	}
}
