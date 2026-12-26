package core_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// TestHandoffContinuesFromCheckpoint proves gate M5: a provider that runs
// out of quota mid-task hands the task to another model, which continues
// from the checkpoint without redoing finished work.
func TestHandoffContinuesFromCheckpoint(t *testing.T) {
	e, runner, _ := newEngine(t,
		runnerfake.Script{
			Model: "cheap/a",
			Outcome: core.Outcome{
				Status: core.OutcomeLimitHit,
				Detail: "rate limit reached",
			},
			Write: map[string]string{"partial.txt": "first half"},
			Checkpoint: &task.Checkpoint{
				Plan:         "write the file in two halves",
				Done:         []string{"wrote the first half"},
				FilesTouched: []string{"partial.txt"},
				Remaining:    []string{"write the second half"},
				Note:         "the second half goes into partial.txt too",
				UpdatedAt:    time.Now(),
			},
		},
		runnerfake.Script{
			Model:   "strong/b",
			Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "finished the second half"},
			Write:   map[string]string{"out.txt": "complete output"},
		},
	)
	tk := submit(t, e, nil)
	final := waitDone(t, e, tk.ID)
	if final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
	if final.HandoffCount != 1 {
		t.Fatalf("handoffs = %d, want 1", final.HandoffCount)
	}
	if len(final.Handoffs) == 1 {
		h := final.Handoffs[0]
		if h.FromModel != "cheap/a" || h.ToModel != "strong/b" {
			t.Errorf("handoff = %s -> %s", h.FromModel, h.ToModel)
		}
		if !strings.Contains(h.Reason, "rate limit") {
			t.Errorf("handoff reason = %q", h.Reason)
		}
	}
	// The second worker received the handoff brief built from the checkpoint.
	calls := runner.Calls()
	if len(calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(calls))
	}
	brief := calls[1].Prompt
	for _, want := range []string{"HANDOFF BRIEF", "write the file in two halves", "wrote the first half", "write the second half", "cheap/a"} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief missing %q", want)
		}
	}
	// The result records both models' usage and the handoff.
	bundle, err := e.Result(context.Background(), tk.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if len(bundle.Handoffs) != 1 {
		t.Errorf("bundle handoffs = %d", len(bundle.Handoffs))
	}
	if len(bundle.Usage) != 2 {
		t.Errorf("bundle usage models = %+v", bundle.Usage)
	}
}

// TestForcedModelWaitsAndResumesOnQuotaReset proves that a forced model
// without switching waits in paused_by_limit and resumes when the quota
// resets.
func TestForcedModelWaitsAndResumesOnQuotaReset(t *testing.T) {
	provider, e := pausedSetup(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "quota reset, finished"},
		Write:   map[string]string{"out.txt": "done"},
	})
	// The provider reports the forced model as limited: this is what the
	// wait observes until the quota resets.
	provider.SetStatus("cheap/a", "limited", time.Now().Add(time.Minute))
	tk := submitForced(t, e)
	// The task is paused on the forced model.
	deadline := time.Now().Add(2 * time.Second)
	var got task.Task
	for time.Now().Before(deadline) {
		g, err := e.Get(context.Background(), tk.ID)
		if err == nil && g.State == task.StatePausedByLimit {
			got = g
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got.State != task.StatePausedByLimit {
		t.Fatalf("state = %s, want paused_by_limit", got.State)
	}
	// The quota resets: the provider reports the model available again.
	provider.SetStatus("cheap/a", "available", time.Now())
	final := waitDone(t, e, tk.ID)
	if final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
	if final.HandoffCount != 0 {
		t.Errorf("forced model without switching must not hand off: %d", final.HandoffCount)
	}
}

// TestResumeTaskWakesPausedTask proves resume_task continues a paused task,
// optionally on another model.
func TestResumeTaskWakesPausedTask(t *testing.T) {
	provider, e := pausedSetup(t, runnerfake.Script{
		Model:   "strong/b",
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "resumed and done"},
		Write:   map[string]string{"out.txt": "done"},
	})
	provider.SetStatus("cheap/a", "limited", time.Now().Add(time.Minute))
	tk := submitForced(t, e)
	eventually(t, 2*time.Second, func() bool {
		g, err := e.Get(context.Background(), tk.ID)
		return err == nil && g.State == task.StatePausedByLimit
	})
	resumed, err := e.Resume(context.Background(), tk.ID, "strong/b", nil)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	final := waitDone(t, e, tk.ID)
	_ = resumed
	if final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
	if final.Model != "strong/b" {
		t.Errorf("model = %s, want strong/b", final.Model)
	}
}

func TestResumeRejectsWrongState(t *testing.T) {
	_, e := pausedSetup(t)
	tk := submit(t, e, nil)
	if _, err := e.Resume(context.Background(), tk.ID, "", nil); err == nil {
		t.Fatal("resume on a running task should fail")
	}
}

// pausedSetup builds an engine whose only model hits its limit immediately.
// When scripts are given they apply after the limit step.
func pausedSetup(t *testing.T, after ...runnerfake.Script) (*fake.Provider, *core.Engine) {
	t.Helper()
	provider := fake.New(fake.Simple("cheap/a", "trivial", "critical"))
	scripts := append([]runnerfake.Script{
		{
			Model:   "cheap/a",
			Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "quota exhausted"},
		},
	}, after...)
	e := newRoutingEngine(t, provider, scripts...)
	return provider, e
}

// submitForced submits a task forced to cheap/a without model switching.
func submitForced(t *testing.T, e *core.Engine) task.Task {
	t.Helper()
	tk, err := e.Submit(context.Background(), task.Request{
		Instructions:     "write the output file",
		Workspace:        t.TempDir(),
		Model:            "cheap/a",
		AllowModelSwitch: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	return tk
}

func boolPtr(v bool) *bool { return &v }

// TestKeyRotationRetriesTheSameModel proves that a limit that only exhausted
// one key of the provider continues on the same model, not on another one.
func TestKeyRotationRetriesTheSameModel(t *testing.T) {
	e, runner, _ := newEngine(t,
		runnerfake.Script{
			Model: "cheap/a",
			Outcome: core.Outcome{
				Status:         core.OutcomeLimitHit,
				Detail:         "rate limit reached",
				RetrySameModel: true,
			},
		},
		runnerfake.Script{
			Model:   "cheap/a",
			Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done on the next key"},
			Write:   map[string]string{"out.txt": "ok"},
		},
	)
	tk := submit(t, e, nil)
	final := waitDone(t, e, tk.ID)
	if final.State != task.StateCompleted {
		t.Fatalf("state = %s: %s", final.State, final.Error)
	}
	if final.HandoffCount != 0 {
		t.Errorf("handoffs = %d, want 0: the model did not change", final.HandoffCount)
	}
	calls := runner.Calls()
	if len(calls) != 2 || calls[0].Model != "cheap/a" || calls[1].Model != "cheap/a" {
		t.Fatalf("calls = %+v, want two runs on cheap/a", calls)
	}
	if !strings.Contains(calls[1].Prompt, "HANDOFF BRIEF") {
		t.Error("the retry must carry the handoff brief so the work continues")
	}
}

// A worker that delivered only a part is neither a success nor a failure.
func TestIncompleteStatusMakesTheTaskPartial(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{
		Outcome: core.Outcome{
			Status: core.OutcomeCompleted, Summary: "did a part\nAURORA-STATUS: INCOMPLETE - tests still fail",
			Documents: []task.Document{{Path: "a.md", Content: "part"}},
		},
	})
	final := waitDone(t, e, submit(t, e, nil).ID)
	if final.State != task.StatePartial || final.Error != "tests still fail" {
		t.Fatalf("state = %s, error = %q", final.State, final.Error)
	}
	bundle, err := e.Result(context.Background(), final.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bundle.Summary, "did a part") || !strings.Contains(bundle.Summary, "Missing: tests still fail.") || len(bundle.Documents) != 1 {
		t.Errorf("the worker's work is missing from the result: %+v", bundle)
	}
}

// Silence proves nothing: a worker that says nothing did not finish.
func TestSilentWorkerFailsTheTask(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "\n"}})
	final := waitDone(t, e, submit(t, e, nil).ID)
	if final.State != task.StateFailed || !strings.Contains(final.Error, "without a final message") {
		t.Fatalf("state = %s, error = %q", final.State, final.Error)
	}
}

// After one task finds a model exhausted, the next tasks skip it during the
// cooldown instead of each hitting the same limit.
func TestLimitCooldownSkipsExhaustedModel(t *testing.T) {
	cfg := testCfg()
	cfg.LimitCooldown = time.Hour
	runner := runnerfake.New(
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "free limit"}},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "one\nAURORA-STATUS: DONE"}},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "two\nAURORA-STATUS: DONE"}},
	)
	provider := fake.New(fake.Simple("cheap/a", "trivial", "easy"), fake.Simple("strong/b", "trivial", "critical"))
	e := core.NewEngine(cfg, memory.New(), scratch.New(filepath.Join(t.TempDir(), "runs")), runner, []core.Provider{provider}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = e.Shutdown(ctx)
	})
	for i := 0; i < 2; i++ {
		if final := waitDone(t, e, submit(t, e, nil).ID); final.State != task.StateCompleted {
			t.Fatalf("task %d state = %s: %s", i, final.State, final.Error)
		}
	}
	calls := runner.Calls()
	if len(calls) != 3 || calls[0].Model != "cheap/a" || calls[1].Model != "strong/b" || calls[2].Model != "strong/b" {
		var got []string
		for _, c := range calls {
			got = append(got, c.Model)
		}
		t.Fatalf("models used = %v, want [cheap/a strong/b strong/b]", got)
	}
}

// When the whole account of a provider hits its usage limit, every model of
// that provider rests, not only the one that ran, so the next task does not
// waste an attempt on a sibling model that shares the same quota.
func TestAccountLimitRestsTheWholeProvider(t *testing.T) {
	cfg := testCfg()
	cfg.LimitCooldown = time.Minute
	cfg.AccountLimitCooldown = time.Hour
	cfg.Models = []core.ModelConfig{
		{ID: "plan/small", Min: "trivial", Max: "critical"},
		{ID: "plan/big", Min: "trivial", Max: "critical"},
		{ID: "other/c", Min: "trivial", Max: "critical"},
	}
	runner := runnerfake.New(
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "plan limit", AccountLimit: true}},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "one\nAURORA-STATUS: DONE"}},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "two\nAURORA-STATUS: DONE"}},
	)
	provider := fake.New(fake.Simple("plan/small", "trivial", "critical"), fake.Simple("plan/big", "trivial", "critical"), fake.Simple("other/c", "trivial", "critical"))
	e := core.NewEngine(cfg, memory.New(), scratch.New(filepath.Join(t.TempDir(), "runs")), runner, []core.Provider{provider}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = e.Shutdown(ctx)
	})
	for i := 0; i < 2; i++ {
		if final := waitDone(t, e, submit(t, e, nil).ID); final.State != task.StateCompleted {
			t.Fatalf("task %d state = %s: %s", i, final.State, final.Error)
		}
	}
	var got []string
	for _, c := range runner.Calls() {
		got = append(got, c.Model)
	}
	want := []string{"plan/small", "other/c", "other/c"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("models used = %v, want %v", got, want)
	}
}
