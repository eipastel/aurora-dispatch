package core_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// startEngine builds an engine over the given parts and shuts it down when
// the test ends.
func startEngine(t *testing.T, cfg core.Config, store core.Store, base string, runner core.Runner, provider core.Provider, opts ...core.EngineOption) *core.Engine {
	t.Helper()
	e := core.NewEngine(cfg, store, scratch.New(base), runner, []core.Provider{provider}, nil, opts...)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = e.Shutdown(ctx)
	})
	return e
}

// runsDir returns a fresh run base directory.
func runsDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "runs")
}

// slowScript is a worker that outlives the test unless cancelled.
func slowScript() runnerfake.Script {
	return runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted}, Delay: time.Minute}
}

// waitState waits until the task reports the wanted state.
func waitState(t *testing.T, e *core.Engine, id string, want task.State) {
	t.Helper()
	eventually(t, 2*time.Second, func() bool {
		got, err := e.Get(context.Background(), id)
		return err == nil && got.State == want
	})
}

// finishSoon waits briefly for a final state.
func finishSoon(t *testing.T, e *core.Engine, id string) task.Task {
	t.Helper()
	tasks, timedOut, err := e.Wait(context.Background(), []string{id}, "all", 2)
	if err != nil || timedOut {
		got, _ := e.Get(context.Background(), id)
		t.Fatalf("task not finished: state=%s timedOut=%v err=%v", got.State, timedOut, err)
	}
	return tasks[0]
}

// TestCancelAndShutdownStoreTheFinalState proves the final writes survive
// the cancellation of the task's own context.
func TestCancelAndShutdownStoreTheFinalState(t *testing.T) {
	stops := map[task.State]func(*core.Engine, string) error{
		task.StateCancelled: func(e *core.Engine, id string) error {
			_, err := e.Cancel(context.Background(), id)
			return err
		},
		task.StateInterrupted: func(e *core.Engine, _ string) error { return e.Shutdown(context.Background()) },
	}
	for want, stop := range stops {
		t.Run(string(want), func(t *testing.T) {
			recorder := &historyFake{}
			cfg, provider := oneModel()
			e := startEngine(t, cfg, memory.New(), runsDir(t), stoppedRunner{}, provider, core.WithHistory(recorder))
			tk := submit(t, e, nil)
			waitState(t, e, tk.ID, task.StateRunning)
			if err := stop(e, tk.ID); err != nil {
				t.Fatalf("stop: %v", err)
			}
			got, err := e.Get(context.Background(), tk.ID)
			if err != nil || got.State != want {
				t.Fatalf("state = %s, %v, want %s", got.State, err, want)
			}
			if _, err := e.Result(context.Background(), tk.ID); err != nil {
				t.Errorf("result: %v", err)
			}
			if usage, _ := e.TaskUsage(context.Background(), tk.ID); len(usage) != 1 {
				t.Errorf("usage entries = %d, want 1", len(usage))
			}
			if len(recorder.all()) != 1 {
				t.Errorf("history records = %d, want 1", len(recorder.all()))
			}
		})
	}
}

// limitThenDone is a worker that hits its limit once and then finishes.
func limitThenDone() *runnerfake.Runner {
	return runnerfake.New(
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "quota"}},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"}},
	)
}

func oneModel() (core.Config, *fake.Provider) {
	cfg := testCfg()
	cfg.Models = []core.ModelConfig{{ID: "cheap/a", Min: "trivial", Max: "critical"}}
	return cfg, fake.New(fake.Simple("cheap/a", "trivial", "critical"))
}

func TestLimitedModelReturnsAfterItsCooldown(t *testing.T) {
	cfg, provider := oneModel()
	cfg.LimitCooldown = 40 * time.Millisecond
	runner := limitThenDone()
	e := startEngine(t, cfg, memory.New(), runsDir(t), runner, provider)
	if final := finishSoon(t, e, submit(t, e, nil).ID); final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
}

func TestLimitedModelReturnsWhenTheProviderReportsQuota(t *testing.T) {
	cfg, provider := oneModel()
	runner := runnerfake.New(
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "quota"}, Delay: 200 * time.Millisecond},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"}},
	)
	e := startEngine(t, cfg, memory.New(), runsDir(t), runner, provider)
	tk := submit(t, e, nil)
	waitState(t, e, tk.ID, task.StateRunning)
	provider.SetStatus("cheap/a", "limited", time.Time{})
	waitState(t, e, tk.ID, task.StatePausedByLimit)
	provider.SetStatus("cheap/a", "available", time.Time{})
	if final := finishSoon(t, e, tk.ID); final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
}

func TestResumeRetriesALimitedModel(t *testing.T) {
	cfg, provider := oneModel()
	cfg.LimitCooldown = time.Hour
	e := startEngine(t, cfg, memory.New(), runsDir(t), limitThenDone(), provider)
	tk := submit(t, e, nil)
	waitState(t, e, tk.ID, task.StatePausedByLimit)
	if _, err := e.Resume(context.Background(), tk.ID, "", nil); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if final := finishSoon(t, e, tk.ID); final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
}

// Without a known cooldown a model that keeps hitting its limit is retried
// only after a default delay, never in a hot loop.
func TestLimitWithoutCooldownDoesNotSpin(t *testing.T) {
	for name, forced := range map[string]string{"routed": "", "forced": "cheap/a"} {
		t.Run(name, func(t *testing.T) {
			cfg, provider := oneModel()
			clock := &stepClock{now: time.Now()}
			runner := runnerfake.New(runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit}})
			e := startEngine(t, cfg, memory.New(), runsDir(t), runner, provider, core.WithClock(clock.Now))
			tk := submit(t, e, func(r *task.Request) { r.Model = forced })
			waitState(t, e, tk.ID, task.StatePausedByLimit)
			time.Sleep(100 * time.Millisecond)
			if n := len(runner.Calls()); n != 1 {
				t.Fatalf("runner calls = %d, want 1", n)
			}
			clock.Advance(time.Hour)
			eventually(t, 2*time.Second, func() bool { return len(runner.Calls()) == 2 })
		})
	}
}

// Two server processes that accept a task in the same second must not
// produce the same id.
func TestTaskIDsDifferBetweenEngines(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	var ids []string
	for i := 0; i < 2; i++ {
		e := startEngine(t, testCfg(), memory.New(), runsDir(t), runnerfake.New(),
			fake.New(fake.Simple("cheap/a", "trivial", "critical")), core.WithClock(func() time.Time { return now }))
		ids = append(ids, submit(t, e, nil).ID)
	}
	if ids[0] == ids[1] {
		t.Fatalf("both engines produced %s", ids[0])
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, "t_202612211000000001") || strings.ContainsAny(id, `/\:. `) {
			t.Errorf("id = %q", id)
		}
	}
}

func TestHistorySummaryIsCutOnARuneBoundary(t *testing.T) {
	recorder := &historyFake{}
	e, _, _ := newEngineWith(t, recorder, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: strings.Repeat("é", 300)},
	})
	finishSoon(t, e, submit(t, e, nil).ID)
	eventually(t, time.Second, func() bool { return len(recorder.all()) == 1 })
	got := recorder.all()[0].Summary
	if !utf8.ValidString(got) || len(got) > 200 || !strings.HasSuffix(got, "...") {
		t.Fatalf("summary = %q", got)
	}
}

// TestResultIsStoredBeforeTheFinalState proves that whoever sees a task
// finished can read its result, and that a worker stopped before reporting
// adds no nameless model to the usage.
func TestResultIsStoredBeforeTheFinalState(t *testing.T) {
	cfg, provider := oneModel()
	e := startEngine(t, cfg, orderStore{Store: memory.New(), t: t}, runsDir(t), runnerfake.New(slowScript()), provider)
	tk := submit(t, e, nil)
	waitState(t, e, tk.ID, task.StateRunning)
	if _, err := e.Cancel(context.Background(), tk.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	bundle, err := e.Result(context.Background(), tk.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if len(bundle.Usage) != 0 {
		t.Errorf("usage = %+v, want none", bundle.Usage)
	}
}
