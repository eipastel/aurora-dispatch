package core_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// interruptedRunner does half of the task and then works until stopped.
type interruptedRunner struct{}

// Run implements core.Runner.
func (interruptedRunner) Run(ctx context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	cp := task.Checkpoint{Plan: "two halves", Done: []string{"wrote the first half"}, UpdatedAt: time.Now()}
	if err := scratch.WriteCheckpointFile(spec.CheckpointPath, cp); err != nil {
		return core.Outcome{}, err
	}
	<-ctx.Done()
	return core.Outcome{
		Status: core.OutcomeFailed, FilesChanged: []task.FileChange{{Path: "first.txt", Change: "added"}},
		Documents: []task.Document{{Path: "first.txt", Content: "1"}},
		Diff:      "first diff", Usage: task.Usage{InputTokens: 7},
	}, nil
}

// finishingRunner completes the task and remembers what it was told.
type finishingRunner struct {
	runs   atomic.Int64
	prompt atomic.Value
}

// Run implements core.Runner.
func (r *finishingRunner) Run(_ context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	r.runs.Add(1)
	r.prompt.Store(spec.Prompt)
	return core.Outcome{
		Status: core.OutcomeCompleted, Summary: "both halves\nAURORA-STATUS: DONE",
		FilesChanged: []task.FileChange{{Path: "second.txt", Change: "added"}},
		Diff:         "second diff", Usage: task.Usage{InputTokens: 5},
	}, nil
}

// A closed session must not cost the work already done: another server
// continues the task from its checkpoint.
func TestResumeContinuesAnInterruptedTask(t *testing.T) {
	ctx := context.Background()
	store, base := memory.New(), runsDir(t)
	cfg, provider := oneModel()
	closed := startEngine(t, cfg, store, base, interruptedRunner{}, provider)
	tk := submit(t, closed, nil)
	eventually(t, 2*time.Second, func() bool {
		_, ok, err := scratch.New(base).ReadCheckpoint(tk.ID)
		return err == nil && ok
	})
	if err := closed.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, store, tk.ID); got != task.StateInterrupted {
		t.Fatalf("state = %s, want interrupted", got)
	}

	runner := &finishingRunner{}
	next := startEngine(t, cfg, store, base, runner, provider)
	maintain(t, next, 1, 0) // The purge must leave the checkpoint alone.
	var wins atomic.Int64
	var wg sync.WaitGroup
	for range 4 { // Several sessions may try at once.
		wg.Go(func() {
			switch _, err := next.Resume(ctx, tk.ID, "", nil); {
			case err == nil:
				wins.Add(1)
			case !errors.Is(err, task.ErrInvalidState):
				t.Errorf("resume: %v", err)
			}
		})
	}
	wg.Wait()
	final := finishSoon(t, next, tk.ID)
	if final.State != task.StateCompleted || final.Error != "" || wins.Load() != 1 || runner.runs.Load() != 1 {
		t.Fatalf("task = %s %q, %d resumes won, %d runs", final.State, final.Error, wins.Load(), runner.runs.Load())
	}
	if prompt := runner.prompt.Load().(string); !strings.Contains(prompt, "wrote the first half") {
		t.Errorf("the worker was not told what is done: %s", prompt)
	}
	result, err := next.Result(ctx, tk.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.FilesChanged) != 2 || len(result.Documents) != 1 || !strings.Contains(result.Diff, "first diff") || !strings.Contains(result.Diff, "second diff") {
		t.Errorf("result misses work: %+v", result)
	}
	if len(result.Usage) != 1 || result.Usage[0].InputTokens != 12 {
		t.Errorf("usage = %+v, want 12 input tokens", result.Usage)
	}
}

func TestResumeRefusesFinishedTasks(t *testing.T) {
	store := memory.New()
	cfg, provider := oneModel()
	e := startEngine(t, cfg, store, runsDir(t), &finishingRunner{}, provider)
	tk := submit(t, e, nil)
	finishSoon(t, e, tk.ID)
	if _, err := e.Resume(context.Background(), tk.ID, "", nil); !errors.Is(err, task.ErrInvalidState) {
		t.Errorf("err = %v, want invalid state", err)
	}
}
