//go:build integration

// The M5 gate, end to end through the real MCP transport: a provider that
// runs out of quota mid-task hands the task to another model, which
// continues from the checkpoint.
package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHandoffEndToEndOverMCP(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [
			{"id": "cheap/a", "min": "trivial", "max": "easy"},
			{"id": "strong/b", "min": "medium", "max": "critical"}
		],
		"fake": {
			"steps": [
				{
					"model": "cheap/a",
					"status": "limit_hit",
					"detail": "rate limit reached for requests",
					"write": {"partial.txt": "first half"},
					"checkpoint": {
						"plan": "write the output in two halves",
						"done": ["wrote the first half"],
						"files_touched": ["partial.txt"],
						"remaining": ["write the second half"],
						"note": "second half also goes into partial.txt"
					}
				},
				{
					"model": "strong/b",
					"status": "completed",
					"summary": "finished the second half from the checkpoint",
					"write": {"partial.txt": "first half and second half", "out.txt": "final"}
				}
			]
		}
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	submitted := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions":    "write the output file in two halves",
		"difficulty_hint": "easy",
		"workspace":       ws,
		"deliverables":    []string{"out.txt"},
	})
	id, _ := submitted["task_id"].(string)

	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id},
		"timeout":  30,
	})
	if wait["timed_out"] == true {
		t.Fatalf("task did not finish: %v", wait)
	}
	tasks, _ := wait["tasks"].([]any)
	if state, _ := tasks[0].(map[string]any)["state"].(string); state != "completed" {
		t.Fatalf("state = %s, want completed", state)
	}

	result := callTool(t, ctx, session, "get_result", map[string]any{"task_id": id})
	handoffs, _ := result["handoffs"].([]any)
	if len(handoffs) != 1 {
		t.Fatalf("handoffs = %v, want exactly one", handoffs)
	}
	h := handoffs[0].(map[string]any)
	if h["from_model"] != "cheap/a" || h["to_model"] != "strong/b" {
		t.Errorf("handoff = %v", h)
	}
	usage, _ := result["usage"].([]any)
	if len(usage) != 2 {
		t.Errorf("usage = %v, want entries for both models", usage)
	}
	// The workspace holds the joined output and nothing else.
	entries, err := os.ReadDir(ws)
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	allowed := map[string]bool{"partial.txt": true, "out.txt": true}
	for _, e := range entries {
		if !allowed[e.Name()] {
			t.Errorf("unexpected file in workspace: %s", e.Name())
		}
	}
}
