package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// A large task must not start again because its worker ran out of time.
func TestATaskThatReachesItsTimeLimitCanContinue(t *testing.T) {
	ctx := context.Background()
	e, runner, _ := newEngine(t,
		runnerfake.Script{
			Outcome:    core.Outcome{Status: core.OutcomeTimedOut, Summary: "half way", Detail: "worker stopped: time limit of 2h0m0s reached"},
			Checkpoint: &task.Checkpoint{Plan: "p", Done: []string{"wrote the first half"}, UpdatedAt: time.Now()},
		},
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"}},
	)
	tk := submit(t, e, func(r *task.Request) { r.TimeLimit = 2 * time.Hour })
	stopped := finishSoon(t, e, tk.ID)
	if stopped.State != task.StateInterrupted || !strings.Contains(stopped.Error, "time limit of 2h0m0s") || !strings.Contains(stopped.Error, "resume_task") {
		t.Fatalf("task = %s %q", stopped.State, stopped.Error)
	}
	if result, err := e.Result(ctx, tk.ID); err != nil || !strings.Contains(result.Summary, "half way") {
		t.Errorf("summary = %q, %v; want the worker's last message", result.Summary, err)
	}

	if _, err := e.Resume(ctx, tk.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if final := finishSoon(t, e, tk.ID); final.State != task.StateCompleted {
		t.Fatalf("resumed task = %s %q", final.State, final.Error)
	}
	calls := runner.Calls()
	if len(calls) != 2 || calls[0].TimeLimit != 2*time.Hour || calls[1].TimeLimit != 2*time.Hour {
		t.Fatalf("runs = %+v, want two with the limit of the task", calls)
	}
	prompt := calls[1].Prompt
	if !strings.Contains(prompt, "wrote the first half") || !strings.Contains(prompt, "stopped because: worker stopped: time limit of 2h0m0s reached.") {
		t.Errorf("the next worker was told: %s", prompt)
	}
}
