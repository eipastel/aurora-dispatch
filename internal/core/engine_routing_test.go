package core_test

import (
	"context"
	"errors"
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

// newRoutingEngine builds an engine with a scriptable provider so tests can
// control statuses and quota.
func newRoutingEngine(t *testing.T, provider *fake.Provider, scripts ...runnerfake.Script) *core.Engine {
	t.Helper()
	runner := runnerfake.New(scripts...)
	engine := core.NewEngine(testCfg(), memory.New(), scratch.New(filepath.Join(t.TempDir(), "runs")), runner,
		[]core.Provider{provider}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = engine.Shutdown(ctx)
	})
	return engine
}

func TestEasyTaskGoesToCheapModel(t *testing.T) {
	e, runner, _ := newEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
	})
	tk := submit(t, e, func(r *task.Request) { r.Outputs = []string{"code"} })
	waitDone(t, e, tk.ID)
	calls := runner.Calls()
	if len(calls) != 1 || calls[0].Model != "cheap/a" {
		t.Fatalf("easy task ran on %v, want cheap/a", calls)
	}
}

func TestHardTaskGoesToStrongModel(t *testing.T) {
	e, runner, _ := newEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
	})
	tk := submit(t, e, func(r *task.Request) {
		r.Instructions = "Design and implement a distributed database migration with authentication, encryption and performance optimization. First refactor the parser, then rewrite the protocol layer. Also add tests to prove there is no race or leak, and audit the security of the transaction algorithm. After that optimize the schema and verify the concurrent behavior. Finally document the architecture, the migration plan and the operational runbook for the on-call engineers."
		r.Outputs = []string{"code", "docs", "analysis", "review"}
		r.DifficultyHint = ""
	})
	waitDone(t, e, tk.ID)
	calls := runner.Calls()
	if len(calls) != 1 || calls[0].Model != "strong/b" {
		t.Fatalf("hard task ran on %v, want strong/b", calls)
	}
}

func TestForcedModelIsNeverOverridden(t *testing.T) {
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "easy"),
		fake.Simple("strong/b", "medium", "critical"),
	)
	provider.SetStatus("strong/b", "limited", time.Time{})
	e := newRoutingEngine(t, provider, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
	})
	tk, err := e.Submit(context.Background(), task.Request{
		Instructions: "add two numbers",
		Workspace:    t.TempDir(),
		Model:        "strong/b",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if tk.Model != "strong/b" {
		t.Errorf("submit model = %s, want forced strong/b", tk.Model)
	}
	final := waitDone(t, e, tk.ID)
	if final.Model != "strong/b" {
		t.Errorf("final model = %s, want strong/b", final.Model)
	}
}

func TestForcedUnavailableModelRejected(t *testing.T) {
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "critical"),
	)
	provider.SetStatus("cheap/a", "unavailable", time.Time{})
	e := newRoutingEngine(t, provider)
	_, err := e.Submit(context.Background(), task.Request{
		Instructions:     "x",
		Workspace:        t.TempDir(),
		Model:            "cheap/a",
		AllowModelSwitch: boolPtr(false),
	})
	var te *task.Error
	if !errors.As(err, &te) || te.Code != "model_unavailable" {
		t.Fatalf("got %v, want model_unavailable", err)
	}
	// A limited model is accepted: the task waits for the quota reset.
	provider.SetStatus("cheap/a", "limited", time.Now().Add(time.Minute))
	tk, err := e.Submit(context.Background(), task.Request{
		Instructions:     "x",
		Workspace:        t.TempDir(),
		Model:            "cheap/a",
		AllowModelSwitch: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("limited forced model should be accepted: %v", err)
	}
	if _, err := e.Cancel(context.Background(), tk.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
}

func TestForcedUnknownModelRejected(t *testing.T) {
	e, _, _ := newEngine(t)
	_, err := e.Submit(context.Background(), task.Request{
		Instructions: "x",
		Workspace:    t.TempDir(),
		Model:        "ghost/g",
	})
	var te *task.Error
	if !errors.As(err, &te) || te.Code != "model_not_found" {
		t.Fatalf("got %v, want model_not_found", err)
	}
}

func TestListModelsShowsQuotaAndRunning(t *testing.T) {
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "easy"),
		fake.Simple("strong/b", "medium", "critical"),
	)
	provider.SetQuota("cheap/a", 42, "requests")
	e := newRoutingEngine(t, provider, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
		Delay:   300 * time.Millisecond,
	})
	tk := submit(t, e, nil)

	// While the task runs, some model reports a running task.
	var running int
	eventually(t, 2*time.Second, func() bool {
		list, err := e.Models(context.Background())
		if err != nil {
			t.Fatalf("models: %v", err)
		}
		running = 0
		for _, m := range list {
			running += m.RunningTasks
		}
		return running > 0
	})
	if running == 0 {
		t.Fatal("no model reported running tasks while a task ran")
	}

	waitDone(t, e, tk.ID)
	final, err := e.Models(context.Background())
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	for _, m := range final {
		if m.RunningTasks != 0 {
			t.Errorf("model %s still reports running tasks after completion", m.ID)
		}
		if m.ID == "cheap/a" && (m.Quota != 42 || m.QuotaUnit != "requests") {
			t.Errorf("quota = %d %s, want 42 requests", m.Quota, m.QuotaUnit)
		}
	}
}

// TestForcedCappedModelIsNotRun proves a hard cap holds even when the caller
// forces the model: it is rejected up front when switching is not allowed,
// and the task moves to another model when switching is allowed.
func TestForcedCappedModelIsNotRun(t *testing.T) {
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "critical"),
		fake.Simple("strong/b", "trivial", "critical"),
	)
	provider.SetStatus("cheap/a", "capped", time.Time{})
	e := newRoutingEngine(t, provider)
	_, err := e.Submit(context.Background(), task.Request{
		Instructions: "x", Workspace: t.TempDir(), Model: "cheap/a", AllowModelSwitch: boolPtr(false),
	})
	var te *task.Error
	if !errors.As(err, &te) || te.Code != "model_unavailable" {
		t.Fatalf("capped forced model without switching: got %v, want model_unavailable", err)
	}
	tk, err := e.Submit(context.Background(), task.Request{
		Instructions: "x", Workspace: t.TempDir(), Model: "cheap/a", AllowModelSwitch: boolPtr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	final := waitDone(t, e, tk.ID)
	if final.Model != "strong/b" {
		t.Errorf("model = %s, want strong/b: the capped model must not run", final.Model)
	}
}
