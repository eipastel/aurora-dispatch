//go:build integration

// A direct check of the runner against the real opencode CLI. Set
// AURORA_E2E=1 to run it.
package opencode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// testEnv reads an environment variable.
func testEnv(key string) string { return os.Getenv(key) }

// testContext returns a long-lived context for the test.
func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// buildTestPrompt mirrors the engine's prompt shape without importing core.
func buildTestPrompt(tk task.Task, checkpointPath string) string {
	return "TASK\n\n" + tk.Instructions + "\n\nREQUIREMENTS\n- Work only inside the workspace.\n\nCHECKPOINT FILE: " + checkpointPath + "\n"
}

func TestRunnerDirectAgainstRealOpenCode(t *testing.T) {
	if testEnv("AURORA_E2E") != "1" {
		t.Skip("AURORA_E2E=1 not set; skipping the real opencode check")
	}
	ws := t.TempDir()
	runDir := t.TempDir()
	checkpoint := filepath.Join(runDir, "checkpoint.json")
	tk := task.Task{
		ID:           "t_manual",
		Instructions: "Create a file named hello.txt containing exactly the word hello. Create no other files.",
		Workspace:    ws,
	}
	r := New(Config{}, nil)
	spec := core.RunnerSpec{
		TaskID:         tk.ID,
		Model:          "openrouter/z-ai/glm-5.3-flash",
		Workspace:      ws,
		RunDir:         runDir,
		CheckpointPath: checkpoint,
		Prompt:         buildTestPrompt(tk, checkpoint),
		Deliverables:   []string{"hello.txt"},
	}
	outcome, err := r.Run(testContext(t), spec)
	t.Logf("outcome: status=%s summary=%q detail=%q usage=%+v", outcome.Status, outcome.Summary, outcome.Detail, outcome.Usage)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
}
