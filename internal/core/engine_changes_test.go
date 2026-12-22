package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// TestSubmitWithoutModels gives the stable error code and message.
func TestSubmitWithoutModels(t *testing.T) {
	cfg := testCfg()
	cfg.Models = nil
	provider := fake.New()
	engine := core.NewEngine(cfg, memory.New(), scratch.New(t.TempDir()),
		runnerfake.New(), []core.Provider{provider}, nil)
	_, err := engine.Submit(context.Background(), task.Request{
		Instructions: "x",
		Workspace:    t.TempDir(),
	})
	var te *task.Error
	if !errors.As(err, &te) || te.Code != "no_models_configured" {
		t.Fatalf("got %v, want no_models_configured", err)
	}
	// list_models with no models is valid and empty.
	models, err := engine.Models(context.Background())
	if err != nil || len(models) != 0 {
		t.Fatalf("models = %v, %v", models, err)
	}
}

// meetingRunner completes a worker only when another one runs beside it.
type meetingRunner struct{ both chan struct{} }

// Run implements core.Runner.
func (r meetingRunner) Run(context.Context, core.RunnerSpec) (core.Outcome, error) {
	select {
	case r.both <- struct{}{}:
	case <-r.both:
	case <-time.After(20 * time.Second):
		return core.Outcome{Status: core.OutcomeFailed, Detail: "no other worker ran at the same time"}, nil
	}
	return core.Outcome{Status: core.OutcomeCompleted, Summary: "met"}, nil
}

// TestParallelSameWorkspace proves ADR-0012: two tasks on the same workspace
// run in parallel; neither waits for the other.
func TestParallelSameWorkspace(t *testing.T) {
	e := startEngine(t, testCfg(), memory.New(), runsDir(t), meetingRunner{both: make(chan struct{})},
		fake.New(fake.Simple("cheap/a", "trivial", "critical")))
	ws := t.TempDir()
	inSameWorkspace := func(r *task.Request) { r.Workspace = ws }
	first, second := submit(t, e, inSameWorkspace), submit(t, e, inSameWorkspace)
	tasks, timedOut, err := e.Wait(context.Background(), []string{first.ID, second.ID}, "all", 30)
	if err != nil || timedOut {
		t.Fatalf("wait: %v, %v", timedOut, err)
	}
	for _, tk := range tasks {
		if tk.State != task.StateCompleted {
			t.Errorf("state = %s (%s)", tk.State, tk.Error)
		}
	}
}

// TestUsageTotalsAfterTask proves the ledger receives one row per attempt
// and get_task/get_usage see it.
func TestUsageTotalsAfterTask(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{
		Outcome: core.Outcome{
			Status:  core.OutcomeCompleted,
			Summary: "done",
			Usage: task.Usage{
				InputTokens: 100, OutputTokens: 20, ReasoningTokens: 5,
				CacheReadTokens: 3, CacheWriteTokens: 4, Steps: 2, CostUSD: 0.01,
			},
		},
	})
	tk := submit(t, e, nil)
	waitDone(t, e, tk.ID)
	usage, err := e.TaskUsage(context.Background(), tk.ID)
	if err != nil || len(usage) != 1 {
		t.Fatalf("task usage = %v, %v", usage, err)
	}
	if usage[0].Model != "cheap/a" || usage[0].Provider != "cheap" || usage[0].Steps != 2 {
		t.Errorf("usage = %+v", usage[0])
	}
	totals, err := e.UsageTotals(context.Background(), nil, nil, "")
	if err != nil || len(totals.ByModel) != 1 {
		t.Fatalf("totals = %+v, %v", totals, err)
	}
	if totals.ByModel[0].CostUSD != 0.01 {
		t.Errorf("cost = %v", totals.ByModel[0].CostUSD)
	}
}
