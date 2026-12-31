package core_test

import (
	"context"
	"errors"
	"os"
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

// testCfg is the engine configuration used by the tests: fast polls, two
// models, short retention.
func testCfg() core.Config {
	return core.Config{
		Models: []core.ModelConfig{
			{ID: "cheap/a", Min: "trivial", Max: "easy"},
			{ID: "strong/b", Min: "medium", Max: "critical"},
		},
		Retention:              time.Hour,
		PollInterval:           5 * time.Millisecond,
		ResumePollInterval:     5 * time.Millisecond,
		CheckpointPollInterval: 5 * time.Millisecond,
	}
}

// newEngine wires an engine with the given scripts and a scratch base in a
// temp dir. It returns the runner (for call assertions) and the run-dir base
// (for cleanliness assertions).
func newEngine(t *testing.T, scripts ...runnerfake.Script) (*core.Engine, *runnerfake.Runner, string) {
	t.Helper()
	provider := fake.New(
		fake.Simple("cheap/a", "trivial", "easy"),
		fake.Simple("strong/b", "medium", "critical"),
	)
	runner := runnerfake.New(scripts...)
	base := filepath.Join(t.TempDir(), "runs")
	engine := core.NewEngine(testCfg(), memory.New(), scratch.New(base), runner,
		[]core.Provider{provider}, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = engine.Shutdown(ctx)
	})
	return engine, runner, base
}

// submit is a helper that submits a valid request to a temp workspace.
func submit(t *testing.T, e *core.Engine, mut func(*task.Request)) task.Task {
	t.Helper()
	ws := t.TempDir()
	req := task.Request{
		Instructions: "write the output file",
		Workspace:    ws,
		Deliverables: []string{"out.txt"},
		// Without a hint a task is medium at least.
		DifficultyHint: "trivial",
	}
	if mut != nil {
		mut(&req)
	}
	tk, err := e.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	return tk
}

// waitDone waits until the task reaches a final state and returns it.
func waitDone(t *testing.T, e *core.Engine, id string) task.Task {
	t.Helper()
	tasks, timedOut, err := e.Wait(context.Background(), []string{id}, "all", 10)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if timedOut {
		t.Fatalf("task %s did not finish in time", id)
	}
	return tasks[0]
}

// eventually waits until check passes or the timeout expires.
func eventually(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestSubmitCompletesWithFakes(t *testing.T) {
	e, runner, runsBase := newEngine(t, runnerfake.Complete("cheap/a", "out.txt", "hello", "wrote hello"))
	tk := submit(t, e, nil)
	final := waitDone(t, e, tk.ID)
	if final.State != task.StateCompleted {
		t.Fatalf("state = %s (%s)", final.State, final.Error)
	}
	if final.Model != "cheap/a" {
		t.Errorf("model = %s, want cheap/a", final.Model)
	}
	bundle, err := e.Result(context.Background(), tk.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if !strings.Contains(bundle.Summary, "wrote hello") {
		t.Errorf("summary = %q", bundle.Summary)
	}
	if len(bundle.FilesChanged) != 1 || bundle.FilesChanged[0].Path != "out.txt" {
		t.Errorf("files changed = %+v", bundle.FilesChanged)
	}
	if !strings.Contains(bundle.Diff, "+hello") {
		t.Errorf("diff = %q", bundle.Diff)
	}
	if len(bundle.Documents) != 1 || bundle.Documents[0].Content != "hello" {
		t.Errorf("documents = %+v", bundle.Documents)
	}
	if len(bundle.Usage) != 1 || bundle.Usage[0].Model != "cheap/a" {
		t.Errorf("usage = %+v", bundle.Usage)
	}
	// The workspace holds only the requested output.
	entries, _ := os.ReadDir(tk.Workspace)
	if len(entries) != 1 || entries[0].Name() != "out.txt" {
		t.Errorf("workspace entries = %v", entries)
	}
	// The run directory is gone.
	if _, err := os.Stat(filepath.Join(runsBase, tk.ID)); !os.IsNotExist(err) {
		t.Error("run directory should be removed")
	}
	// The runner received the task rules.
	calls := runner.Calls()
	if len(calls) != 1 {
		t.Fatalf("runner calls = %d", len(calls))
	}
	if !strings.Contains(calls[0].Prompt, "CHECKPOINT FILE:") {
		t.Error("prompt should carry the checkpoint protocol")
	}
	if calls[0].Model != "cheap/a" {
		t.Errorf("runner model = %s", calls[0].Model)
	}
}

func TestSubmitValidation(t *testing.T) {
	e, _, _ := newEngine(t)
	ws := t.TempDir()
	tests := []struct {
		name string
		req  task.Request
		code string
	}{
		{"relative workspace", task.Request{Instructions: "x", Workspace: "rel"}, "invalid_workspace"},
		{"missing workspace", task.Request{Instructions: "x", Workspace: filepath.Join(ws, "nope")}, "invalid_workspace"},
		{"empty instructions", task.Request{Instructions: "", Workspace: ws}, "invalid_argument"},
		{"unknown forced model", task.Request{Instructions: "x", Workspace: ws, Model: "ghost/g"}, "model_not_found"},
	}
	for _, tt := range tests {
		_, err := e.Submit(context.Background(), tt.req)
		var te *task.Error
		if !errors.As(err, &te) || te.Code != tt.code {
			t.Errorf("%s: got %v, want %s", tt.name, err, tt.code)
		}
	}
}

func TestWaitModesAndTimeout(t *testing.T) {
	e, _, _ := newEngine(t,
		runnerfake.Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "fast"}, Delay: 500 * time.Millisecond},
	)
	tk := submit(t, e, nil)
	// Timeout on "all" returns timed_out without error.
	_, timedOut, err := e.Wait(context.Background(), []string{tk.ID}, "all", 0.05)
	if err != nil || !timedOut {
		t.Fatalf("expected timeout, got %v, %v", timedOut, err)
	}
	waitDone(t, e, tk.ID)
	// After completion, "any" returns immediately.
	_, timedOut, err = e.Wait(context.Background(), []string{tk.ID}, "any", 1)
	if err != nil || timedOut {
		t.Fatalf("expected immediate return, got %v, %v", timedOut, err)
	}
	if _, _, err := e.Wait(context.Background(), nil, "all", 1); err == nil {
		t.Error("empty ids should fail")
	}
	if _, _, err := e.Wait(context.Background(), []string{"t_x"}, "all", 0.1); err == nil {
		t.Error("unknown id should fail")
	}
}

func TestFailedTaskKeepsWorkspaceChanges(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeFailed, Detail: "the model refused"},
		Write:   map[string]string{"partial.txt": "half done"},
	})
	ws := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	tk, err := e.Submit(context.Background(), task.Request{Instructions: "x", Workspace: ws})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	final := waitDone(t, e, tk.ID)
	if final.State != task.StateFailed {
		t.Fatalf("state = %s", final.State)
	}
	if final.Error != "the model refused" {
		t.Errorf("error = %q", final.Error)
	}
	bundle, err := e.Result(context.Background(), tk.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if !strings.Contains(bundle.Summary, "The task failed") {
		t.Errorf("summary = %q", bundle.Summary)
	}
	// The workspace keeps what the worker did; nothing is reverted.
	if _, err := os.Stat(filepath.Join(ws, "partial.txt")); err != nil {
		t.Error("partial.txt should remain (no revert)")
	}
	content, _ := os.ReadFile(filepath.Join(ws, "keep.txt"))
	if string(content) != "keep" {
		t.Errorf("keep.txt = %q", content)
	}
	// The bundle reports what the worker changed.
	found := false
	for _, fc := range bundle.FilesChanged {
		if fc.Path == "partial.txt" {
			found = true
		}
	}
	if !found {
		t.Errorf("files changed = %+v", bundle.FilesChanged)
	}
}

// TestPromptGivesTheCheckpointPathWithForwardSlashes keeps a Windows path
// from losing its backslashes inside a worker's shell command.
func TestPromptGivesTheCheckpointPathWithForwardSlashes(t *testing.T) {
	prompt := core.BuildPrompt(task.Task{Instructions: "x"}, core.ProjectGuide{}, "", `C:\Users\me\.aurora-dispatch\runs\t1\checkpoint.json`, time.Hour)
	if !strings.Contains(prompt, "CHECKPOINT FILE: C:/Users/me/.aurora-dispatch/runs/t1/checkpoint.json") {
		t.Errorf("prompt does not carry a forward-slash checkpoint path:\n%s", prompt)
	}
}
