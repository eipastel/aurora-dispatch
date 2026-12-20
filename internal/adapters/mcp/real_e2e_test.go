//go:build integration

// The real-model acceptance test, end to end through the real MCP transport
// (opencode + openrouter/z-ai/glm-5.3-flash). It needs no credentials from
// the test itself: the opencode CLI uses its own credential store. Set
// AURORA_E2E=1 to run it.
package mcp_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRealTaskEndToEnd(t *testing.T) {
	if os.Getenv("AURORA_E2E") != "1" {
		t.Skip("AURORA_E2E=1 not set; skipping the real-model end-to-end test")
	}
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	stateDir := filepath.Join(dir, "state-home")
	// Write a minimal config without models and add the model through the
	// CLI, the way an operator would.
	if err := os.WriteFile(configPath, []byte(`{"store": "sqlite", "runner": "opencode"}`), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	add := exec.Command(bin, "models", "add", "openrouter/z-ai/glm-5.3-flash",
		"--min", "trivial", "--max", "critical", "-config", configPath, "-state-dir", stateDir)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("models add: %v: %s", err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	session := connectServerAt(t, ctx, bin, configPath, stateDir)
	defer session.Close()

	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	submitted := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "Initialize a Go module named example.com/greet in this directory. " +
			"Create greeting.go with the function Hello(name string) string that returns \"Hello, <name>!\" " +
			"(for example Hello(\"Ada\") == \"Hello, Ada!\"). Create greeting_test.go with a table-driven test " +
			"for Hello covering at least an ordinary name and an empty name. Run the tests with go test ./... " +
			"and make them pass. Create no other files.",
		"workspace":    ws,
		"output":       []string{"code"},
		"deliverables": []string{"greeting.go", "greeting_test.go"},
		"title":        "greet function with tests",
	})
	id, _ := submitted["task_id"].(string)
	if id == "" {
		t.Fatalf("submit failed: %v", submitted)
	}

	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id},
		"mode":     "all",
		"timeout":  600,
	})
	if wait["timed_out"] == true {
		status := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id})
		t.Fatalf("task did not finish in time: %v", status)
	}
	tasks, _ := wait["tasks"].([]any)
	state, _ := tasks[0].(map[string]any)["state"].(string)
	if state != "completed" {
		got := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id})
		t.Fatalf("task state = %s: %v", state, got)
	}

	// get_task carries the usage recorded so far.
	taskInfo := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id})
	usage, _ := taskInfo["usage"].([]any)
	if len(usage) == 0 {
		t.Errorf("get_task usage = %v, want entries", usage)
	}

	// The result bundle carries the summary, the changed files and the
	// new usage fields.
	result := callTool(t, ctx, session, "get_result", map[string]any{"task_id": id})
	if result["summary"] == "" {
		t.Errorf("empty summary")
	}
	// The write/edit tool events must surface the Go deliverables; go.mod
	// is usually created through a shell command, which the harness does
	// not expose (best effort, see ADR-0011).
	changed := map[string]bool{}
	for _, raw := range mustSlice(t, result["files_changed"]) {
		fc := raw.(map[string]any)
		changed[fc["path"].(string)] = true
	}
	for _, want := range []string{"greeting.go", "greeting_test.go"} {
		if !changed[want] {
			t.Errorf("file %s not in files_changed: %v", want, changed)
		}
	}
	bundleUsage, _ := result["usage"].([]any)
	if len(bundleUsage) == 0 {
		t.Fatalf("result usage = %v", bundleUsage)
	}
	u := bundleUsage[0].(map[string]any)
	if u["provider"] != "openrouter" || u["model"] != "openrouter/z-ai/glm-5.3-flash" {
		t.Errorf("usage identity = %v", u)
	}
	for _, field := range []string{"input_tokens", "output_tokens", "reasoning_tokens", "steps", "cost_usd", "duration_seconds"} {
		if _, ok := u[field]; !ok {
			t.Errorf("usage field %s missing: %v", field, u)
		}
	}

	// get_usage aggregates the ledger.
	report := callTool(t, ctx, session, "get_usage", map[string]any{})
	byModel, _ := report["by_model"].([]any)
	if len(byModel) == 0 {
		t.Fatalf("get_usage by_model = %v", byModel)
	}

	// The history files exist in the temp state directory.
	index, err := os.ReadFile(filepath.Join(stateDir, "history", "index.jsonl"))
	if err != nil {
		t.Fatalf("history index: %v", err)
	}
	if !strings.Contains(string(index), id) {
		t.Errorf("history index does not mention the task: %s", index)
	}
	matches, _ := filepath.Glob(filepath.Join(stateDir, "history", "*", "*", id+".md"))
	if len(matches) != 1 {
		t.Fatalf("history markdown = %v", matches)
	}

	// The usage ledger rows exist: the CLI prints them from the same store.
	ledger := exec.Command(bin, "usage", "-config", configPath, "-state-dir", stateDir)
	out, err := ledger.CombinedOutput()
	if err != nil {
		t.Fatalf("usage CLI: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "openrouter/z-ai/glm-5.3-flash") {
		t.Errorf("usage CLI output: %s", out)
	}

	// go.mod must exist on disk even though the harness did not expose the
	// change (it was created through a shell command).
	if _, err := os.Stat(filepath.Join(ws, "go.mod")); err != nil {
		t.Errorf("go.mod missing: %v", err)
	}
	// Independent verification: the tests really pass.
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = ws
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test in the workspace failed: %v: %s", err, out)
	}

	// The workspace holds only the requested output: no harness files, no
	// logs, no scratch.
	entries, err := os.ReadDir(ws)
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	allowed := map[string]bool{"go.mod": true, "greeting.go": true, "greeting_test.go": true, "go.sum": true}
	for _, e := range entries {
		if !allowed[e.Name()] {
			t.Errorf("unexpected file in workspace: %s", e.Name())
		}
	}

	// The run directories are gone when the task is done.
	eventually(t, 10*time.Second, func() bool {
		runEntries, err := os.ReadDir(filepath.Join(stateDir, "runs"))
		return err != nil || len(runEntries) == 0
	})
	runEntries, err := os.ReadDir(filepath.Join(stateDir, "runs"))
	if err == nil && len(runEntries) != 0 {
		t.Errorf("runs dir not empty: %v", runEntries)
	}
}

// mustSlice type-asserts a JSON array field.
func mustSlice(t *testing.T, v any) []any {
	t.Helper()
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("expected an array, got %T", v)
	}
	return s
}
