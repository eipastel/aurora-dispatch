package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// sharedServer is one server process with one model over shared state.
func sharedServer(t *testing.T, store core.Store, base string, maxConcurrent int, runner core.Runner) *core.Engine {
	t.Helper()
	cfg := testCfg()
	cfg.LimitCooldown = time.Hour
	cfg.Models = []core.ModelConfig{{ID: "cheap/a", Min: "trivial", Max: "critical", MaxConcurrent: maxConcurrent}}
	return startEngine(t, cfg, store, base, runner, fake.New(fake.Simple("cheap/a", "trivial", "critical")))
}

func TestMaxConcurrentSpansServers(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	first := sharedServer(t, store, base, 1, stoppedRunner{})
	second := sharedServer(t, store, base, 1, stoppedRunner{})
	running := submit(t, first, nil)
	waitState(t, first, running.ID, task.StateRunning)
	waiting := submit(t, second, nil)
	eventually(t, time.Second, func() bool {
		models, err := second.Models(context.Background())
		return err == nil && models[0].RunningTasks == 2
	})
	time.Sleep(50 * time.Millisecond) // Ten polls of the queue.
	if got := stateOf(t, store, waiting.ID); got != task.StateQueued {
		t.Fatalf("second server's task = %s, want queued", got)
	}
	if _, err := first.Cancel(context.Background(), running.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, second, waiting.ID, task.StateRunning)
}

func TestModelLimitIsSharedBetweenServers(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	limited := runnerfake.New(runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit}})
	first := sharedServer(t, store, base, 0, limited)
	waitState(t, first, submit(t, first, nil).ID, task.StatePausedByLimit)
	models, err := sharedServer(t, store, base, 0, stoppedRunner{}).Models(context.Background())
	if err != nil || models[0].Status != routing.ModelLimited {
		t.Fatalf("other server sees %+v, %v", models, err)
	}
}

func TestCancelReachesAnotherServer(t *testing.T) {
	store, base := memory.New(), runsDir(t)
	owner := server(t, store, base, time.Hour)
	tk := submit(t, owner, nil)
	waitState(t, owner, tk.ID, task.StateRunning)
	got, err := server(t, store, base, time.Hour).Cancel(context.Background(), tk.ID)
	if err != nil || got.State != task.StateCancelled {
		t.Fatalf("cancel = %s, %v", got.State, err)
	}
}

// A task whose server is gone is cancelled by maintenance, sooner than a task
// nobody asked to cancel is failed.
func TestMaintainCancelsWhatAStoppedServerCannot(t *testing.T) {
	ctx := context.Background()
	store := memory.New()
	clock := &stepClock{now: time.Now()}
	e := server(t, store, runsDir(t), time.Hour, core.WithClock(clock.Now))
	for _, id := range []string{"t_asked", "t_other"} {
		if err := store.PutTask(ctx, task.Task{ID: id, State: task.StateRunning, UpdatedAt: clock.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.RequestCancel(ctx, "t_asked"); err != nil {
		t.Fatal(err)
	}
	maintain(t, e, 1, 0)
	if got := stateOf(t, store, "t_asked"); got != task.StateRunning {
		t.Fatalf("a run that may be alive = %s", got)
	}
	clock.Advance(61 * time.Minute)
	maintain(t, e, 1, 0)
	if a, b := stateOf(t, store, "t_asked"), stateOf(t, store, "t_other"); a != task.StateCancelled || b != task.StateRunning {
		t.Errorf("asked = %s, other = %s", a, b)
	}
}
