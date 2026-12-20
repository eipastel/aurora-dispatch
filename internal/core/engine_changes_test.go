package core_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

// TestParallelSameWorkspace proves ADR-0012: two tasks on the same workspace
// run in parallel; neither waits for the other.
func TestParallelSameWorkspace(t *testing.T) {
	e, _, _ := newEngine(t,
		runnerfake.Script{
			Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "one"},
			Write:   map[string]string{"one.txt": "one"},
			Delay:   300 * time.Millisecond,
		},
		runnerfake.Script{
			Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "two"},
			Write:   map[string]string{"two.txt": "two"},
			Delay:   300 * time.Millisecond,
		},
	)
	ws := filepath.Join(t.TempDir(), "shared")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	first, err := e.Submit(context.Background(), task.Request{Instructions: "one", Workspace: ws})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	second, err := e.Submit(context.Background(), task.Request{Instructions: "two", Workspace: ws})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	start := time.Now()
	tasks, timedOut, err := e.Wait(context.Background(), []string{first.ID, second.ID}, "all", 30)
	if err != nil || timedOut {
		t.Fatalf("wait: %v, %v", timedOut, err)
	}
	elapsed := time.Since(start)
	// Serialized, two 300 ms workers need 600 ms; parallel they need one.
	if elapsed >= 550*time.Millisecond {
		t.Errorf("tasks were serialized: elapsed %s", elapsed)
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
