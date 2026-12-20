//go:build integration

// Two tasks run in parallel on the SAME workspace through the real MCP
// transport: neither blocks the other (ADR-0012).
package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParallelSameWorkspaceOverMCP(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}],
		"fake": {
			"steps": [
				{"status": "completed", "summary": "first", "write": {"one.txt": "one"}, "delay_ms": 400},
				{"status": "completed", "summary": "second", "write": {"two.txt": "two"}, "delay_ms": 400}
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
	first := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "write one", "workspace": ws, "title": "one",
	})
	second := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "write two", "workspace": ws, "title": "two",
	})
	id1, _ := first["task_id"].(string)
	id2, _ := second["task_id"].(string)

	start := time.Now()
	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id1, id2},
		"mode":     "all",
		"timeout":  60,
	})
	elapsed := time.Since(start)
	if wait["timed_out"] == true {
		t.Fatalf("tasks did not finish: %v", wait)
	}
	// Serialized, two 400 ms workers would need ~800 ms; in parallel they
	// finish in one window plus overhead.
	if elapsed >= 900*time.Millisecond {
		t.Errorf("tasks appear serialized: elapsed %s", elapsed)
	}
	entries, err := os.ReadDir(ws)
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("workspace files = %v", entries)
	}
}
