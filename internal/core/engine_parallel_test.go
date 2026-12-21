package core_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// TestFiftyParallelTasks proves gate M6: 50 parallel tasks complete with no
// data races, no leftover run directories and no stray files in any
// workspace.
func TestFiftyParallelTasks(t *testing.T) {
	e, _, runsBase := newEngine(t)
	const count = 50
	workspaces := make([]string, 0, count)
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ws := filepath.Join(t.TempDir(), fmt.Sprintf("ws%02d", i))
		if err := os.MkdirAll(ws, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		workspaces = append(workspaces, ws)
		tk, err := e.Submit(context.Background(), task.Request{
			Instructions: fmt.Sprintf("task number %d", i),
			Workspace:    ws,
			Deliverables: []string{"out.txt"},
		})
		if err != nil {
			t.Fatalf("submit %d: %v", i, err)
		}
		ids = append(ids, tk.ID)
	}
	tasks, timedOut, err := e.Wait(context.Background(), ids, "all", 60)
	if err != nil || timedOut {
		t.Fatalf("wait: timedOut=%v err=%v", timedOut, err)
	}
	for i, tk := range tasks {
		if tk.State != task.StateCompleted {
			t.Errorf("task %d state = %s (%s)", i, tk.State, tk.Error)
		}
		entries, err := os.ReadDir(workspaces[i])
		if err != nil {
			t.Fatalf("read workspace %d: %v", i, err)
		}
		if len(entries) != 1 || entries[0].Name() != "out.txt" {
			t.Errorf("workspace %d has stray files: %v", i, entries)
		}
	}
	entries, err := os.ReadDir(runsBase)
	if err != nil || len(entries) != 0 {
		t.Errorf("run directories left behind: %v, %v", entries, err)
	}
}

// TestProviderQueueSerializes proves the per-provider queue: with
// max_concurrent=1, workers on the same model never overlap.
func TestProviderQueueSerializes(t *testing.T) {
	provider := fake.New(fake.Simple("cheap/a", "trivial", "critical"))
	cfg := testCfg()
	cfg.Models = []core.ModelConfig{{ID: "cheap/a", Min: "trivial", Max: "critical", MaxConcurrent: 1}}
	e := core.NewEngine(cfg, memory.New(), scratch.New(filepath.Join(t.TempDir(), "runs")),
		newSerialRunner(t), []core.Provider{provider}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = e.Shutdown(ctx)
	})

	const count = 5
	start := time.Now() // before submitting: the first task starts running at once.
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		tk, err := e.Submit(context.Background(), task.Request{
			Instructions: fmt.Sprintf("queued task %d", i),
			Workspace:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		ids = append(ids, tk.ID)
	}
	_, timedOut, err := e.Wait(context.Background(), ids, "all", 30)
	if err != nil || timedOut {
		t.Fatalf("wait: %v, %v", timedOut, err)
	}
	// Five 60 ms executions serialized need at least 300 ms.
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond {
		t.Errorf("queue did not serialize: elapsed %s", elapsed)
	}
}

// serialRunner is a runner that detects overlapping executions.
type serialRunner struct {
	mu         sync.Mutex
	running    int
	overlapped bool
}

// Run tracks concurrency and simulates 60 ms of work.
func (r *serialRunner) Run(ctx context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	r.mu.Lock()
	r.running++
	if r.running > 1 {
		r.overlapped = true
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.running--
		r.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return core.Outcome{Status: core.OutcomeFailed, Detail: "cancelled"}, ctx.Err()
	case <-time.After(60 * time.Millisecond):
	}
	return core.Outcome{Status: core.OutcomeCompleted, Summary: "serial work done"}, nil
}

// newSerialRunner returns the detecting runner.
func newSerialRunner(t *testing.T) *serialRunner {
	t.Helper()
	return &serialRunner{}
}

// TestCancelUnderLoad proves cancellation stays correct with many tasks.
func TestCancelUnderLoad(t *testing.T) {
	scripts := make([]runnerfake.Script, 0, 10)
	for i := 0; i < 10; i++ {
		scripts = append(scripts, runnerfake.Script{
			Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "slow but done"},
			Delay:   2 * time.Second, // Long enough to cancel on a slow machine.
		})
	}
	e, _, runsBase := newEngine(t, scripts...)
	const count = 10
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		tk, err := e.Submit(context.Background(), task.Request{
			Instructions: fmt.Sprintf("cancel load %d", i),
			Workspace:    t.TempDir(),
		})
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		ids = append(ids, tk.ID)
	}
	time.Sleep(30 * time.Millisecond)
	// Cancel the even-numbered tasks mid-flight.
	for i := 0; i < count; i += 2 {
		if _, err := e.Cancel(context.Background(), ids[i]); err != nil {
			t.Fatalf("cancel %d: %v", i, err)
		}
	}
	tasks, timedOut, err := e.Wait(context.Background(), ids, "all", 30)
	if err != nil || timedOut {
		t.Fatalf("wait: %v, %v", timedOut, err)
	}
	cancelled, completed := 0, 0
	for _, tk := range tasks {
		switch tk.State {
		case task.StateCancelled:
			cancelled++
		case task.StateCompleted:
			completed++
		default:
			t.Errorf("unexpected final state %s for %s", tk.State, tk.ID)
		}
	}
	if cancelled != count/2 || completed != count/2 {
		t.Errorf("cancelled=%d completed=%d, want %d/%d", cancelled, completed, count/2, count/2)
	}
	eventually(t, 2*time.Second, func() bool {
		entries, err := os.ReadDir(runsBase)
		return err == nil && len(entries) == 0
	})
}
