package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

const dropped = "ECONNRESET: the socket connection was closed"

// drop is a worker whose connection fails.
func drop() runnerfake.Script {
	return runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeFailed, Detail: dropped, Transient: true}}
}

// done is a worker that finishes.
func done() runnerfake.Script {
	return runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "finished"}}
}

// retryEngine is an engine with a short retry delay.
func retryEngine(t *testing.T, delay time.Duration, scripts ...runnerfake.Script) (*core.Engine, *runnerfake.Runner) {
	t.Helper()
	cfg := testCfg()
	cfg.TransientRetryDelay = delay
	cfg.Models = append(cfg.Models, core.ModelConfig{ID: "spare/c", Min: "medium", Max: "critical"})
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "easy"),
		fake.Simple("strong/b", "medium", "critical"),
		fake.Simple("spare/c", "medium", "critical"),
	)
	runner := runnerfake.New(scripts...)
	return startEngine(t, cfg, memory.New(), runsDir(t), runner, provider), runner
}

func models(r *runnerfake.Runner) []string {
	var ids []string
	for _, c := range r.Calls() {
		ids = append(ids, c.Model)
	}
	return ids
}

func TestTransientFailureRetriesTheSameModel(t *testing.T) {
	first := drop()
	first.Write = map[string]string{"partial.txt": "half"}
	e, runner := retryEngine(t, 5*time.Millisecond, first, done())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	calls := runner.Calls()
	if final.State != task.StateCompleted || len(calls) != 2 || calls[0].Model != calls[1].Model {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, models(runner))
	}
	if final.HandoffCount != 0 || !strings.Contains(calls[1].Prompt, "HANDOFF BRIEF") {
		t.Errorf("handoffs = %d, prompt = %q", final.HandoffCount, calls[1].Prompt)
	}
	bundle, err := e.Result(context.Background(), final.ID)
	if err != nil || len(bundle.FilesChanged) != 1 {
		t.Errorf("files of the failed attempt = %+v, %v", bundle.FilesChanged, err)
	}
}

func TestSecondTransientFailureHandsOff(t *testing.T) {
	e, runner := retryEngine(t, 5*time.Millisecond, drop(), drop(), done())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	got := models(runner)
	if final.State != task.StateCompleted || len(got) != 3 || got[0] != got[1] || got[2] == got[0] {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, got)
	}
	if len(final.Handoffs) != 1 || final.Handoffs[0].Reason != dropped {
		t.Errorf("handoffs = %+v", final.Handoffs)
	}
	// Another task still gets the model: it was not rested.
	next := finishSoon(t, e, submit(t, e, nil).ID)
	if next.Model != got[0] {
		t.Errorf("next task ran on %s, want %s", next.Model, got[0])
	}
}

func TestForcedModelWithoutSwitchFailsOnTheSecondFailure(t *testing.T) {
	e, runner := retryEngine(t, 5*time.Millisecond, drop())
	final := finishSoon(t, e, submitForced(t, e).ID)
	if final.State != task.StateFailed || len(runner.Calls()) != 2 {
		t.Fatalf("state = %s, models = %v", final.State, models(runner))
	}
	if !strings.Contains(final.Error, dropped) || !strings.Contains(final.Error, "failed attempts: 2") {
		t.Errorf("error = %q", final.Error)
	}
}

func TestTransientFailuresAreCapped(t *testing.T) {
	e, runner := retryEngine(t, 5*time.Millisecond, drop())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	if final.State != task.StateFailed || len(runner.Calls()) != 4 {
		t.Fatalf("state = %s, models = %v", final.State, models(runner))
	}
	if !strings.Contains(final.Error, dropped) || !strings.Contains(final.Error, "failed attempts: 4") {
		t.Errorf("error = %q", final.Error)
	}
}

func TestCancelDuringTheRetryWait(t *testing.T) {
	e, _ := retryEngine(t, time.Minute, drop())
	tk := submit(t, e, nil)
	eventually(t, 2*time.Second, func() bool {
		usage, err := e.TaskUsage(context.Background(), tk.ID)
		return err == nil && len(usage) == 1
	})
	if _, err := e.Cancel(context.Background(), tk.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if final := finishSoon(t, e, tk.ID); final.State != task.StateCancelled {
		t.Errorf("state = %s (%s)", final.State, final.Error)
	}
}

func TestOtherFailuresAreNotRetried(t *testing.T) {
	failure := drop()
	failure.Outcome.Transient = false
	e, runner := retryEngine(t, 5*time.Millisecond, failure, done())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	if final.State != task.StateFailed || len(runner.Calls()) != 1 || final.Error != dropped {
		t.Errorf("state = %s (%s), models = %v", final.State, final.Error, models(runner))
	}
}
