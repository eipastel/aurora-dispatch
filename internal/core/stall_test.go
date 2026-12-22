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

const silent = "worker stopped: no output for 20m0s"

// hang is a worker the runner stopped for printing nothing.
func hang() runnerfake.Script {
	return runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeFailed, Detail: silent, Stalled: true}}
}

func TestStallHandsOffAtOnce(t *testing.T) {
	e, runner := retryEngine(t, time.Minute, hang(), done())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	got := models(runner)
	if final.State != task.StateCompleted || len(got) != 2 || got[0] == got[1] {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, got)
	}
	if len(final.Handoffs) != 1 || final.Handoffs[0].Reason != silent {
		t.Errorf("handoffs = %+v", final.Handoffs)
	}
	if prompt := runner.Calls()[1].Prompt; !strings.Contains(prompt, "HANDOFF BRIEF") || !strings.Contains(prompt, silent) {
		t.Errorf("prompt = %q", prompt)
	}
	// Another task still gets the model: it was not rested.
	if next := finishSoon(t, e, submit(t, e, nil).ID); next.Model != got[0] {
		t.Errorf("next task ran on %s, want %s", next.Model, got[0])
	}
}

func TestStalledModelsAreNotTriedAgain(t *testing.T) {
	e, runner := retryEngine(t, time.Minute, hang())
	final := finishSoon(t, e, submit(t, e, nil).ID)
	got := models(runner)
	if final.State != task.StateInterrupted || len(got) != 3 || got[0] == got[1] || got[0] == got[2] || got[1] == got[2] {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, got)
	}
}

func TestStalledForcedModelCanBeResumedOnAnother(t *testing.T) {
	e, runner := retryEngine(t, time.Minute, hang(), done())
	final := finishSoon(t, e, submitForced(t, e).ID)
	if final.State != task.StateInterrupted || len(runner.Calls()) != 1 {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, models(runner))
	}
	if !strings.HasPrefix(final.Error, silent) || !strings.Contains(final.Error, "resume_task") {
		t.Errorf("error = %q", final.Error)
	}
	if _, err := e.Resume(context.Background(), final.ID, "strong/b", nil); err != nil {
		t.Fatalf("resume: %v", err)
	}
	final = finishSoon(t, e, final.ID)
	if got := models(runner); final.State != task.StateCompleted || len(got) != 2 || got[1] != "strong/b" {
		t.Errorf("state = %s (%s), models = %v", final.State, final.Error, got)
	}
}

func TestStallsAreCapped(t *testing.T) {
	cfg := testCfg()
	provider := fake.New(
		fake.Simple("strong/b", "medium", "critical"),
		fake.Simple("m/1", "medium", "critical"), fake.Simple("m/2", "medium", "critical"),
		fake.Simple("m/3", "medium", "critical"), fake.Simple("m/4", "medium", "critical"),
	)
	for _, id := range []string{"m/1", "m/2", "m/3", "m/4"} {
		cfg.Models = append(cfg.Models, core.ModelConfig{ID: id, Min: "medium", Max: "critical"})
	}
	runner := runnerfake.New(hang())
	e := startEngine(t, cfg, memory.New(), runsDir(t), runner, provider)
	final := finishSoon(t, e, submit(t, e, nil).ID)
	if final.State != task.StateInterrupted || len(runner.Calls()) != 4 {
		t.Fatalf("state = %s (%s), models = %v", final.State, final.Error, models(runner))
	}
	if !strings.Contains(final.Error, "failed attempts: 4") {
		t.Errorf("error = %q", final.Error)
	}
}
