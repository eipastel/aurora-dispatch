package fake

import (
	"os"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestScriptsConsumedInOrder(t *testing.T) {
	r := New(
		Script{Model: "a/m", Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: "limit"}},
		Script{Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"}},
	)
	spec := core.RunnerSpec{Model: "a/m", Workspace: "ws", RunDir: "run", CheckpointPath: "run/cp.json"}
	first, err := r.Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if first.Status != core.OutcomeLimitHit {
		t.Errorf("first = %s, want limit_hit", first.Status)
	}
	second, err := r.Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if second.Status != core.OutcomeCompleted || second.Summary != "done" {
		t.Errorf("second = %+v", second)
	}
	third, err := r.Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("third run: %v", err)
	}
	if third.Status != core.OutcomeCompleted {
		t.Errorf("last script should repeat, got %+v", third)
	}
	if len(r.Calls()) != 3 {
		t.Errorf("calls = %d, want 3", len(r.Calls()))
	}
}

func TestScriptWritesFiles(t *testing.T) {
	r := New(Complete("a/m", "out/result.txt", "hello", "done"))
	spec := core.RunnerSpec{
		Model:     "a/m",
		Workspace: t.TempDir(),
		RunDir:    t.TempDir(),
	}
	outcome, err := r.Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if outcome.Status != core.OutcomeCompleted {
		t.Errorf("status = %s", outcome.Status)
	}
	content, err := os.ReadFile(spec.Workspace + "/out/result.txt")
	if err != nil || string(content) != "hello" {
		t.Errorf("file = %q, %v", content, err)
	}
}
