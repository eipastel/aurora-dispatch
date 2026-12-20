//go:build integration

// Final acceptance item 3: several parallel tasks on separate temporary
// workspaces with a real model. Needs AURORA_E2E=1 and a logged-in
// opencode CLI.
package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRealParallelTasks(t *testing.T) {
	if os.Getenv("AURORA_E2E") != "1" {
		t.Skip("AURORA_E2E=1 not set; skipping the real parallel test")
	}
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "opencode",
		"models": [{"id": "zai/glm-4.7-flash", "min": "trivial", "max": "critical"}]
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	const count = 3
	ids := make([]string, 0, count)
	workspaces := make([]string, 0, count)
	for i := 0; i < count; i++ {
		ws := filepath.Join(dir, "ws"+string(rune('0'+i)))
		if err := os.MkdirAll(ws, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		workspaces = append(workspaces, ws)
		submitted := callTool(t, ctx, session, "submit_task", map[string]any{
			"instructions": "Create a file named note.txt whose only content is exactly the text parallel task done (no period, no extra text). Create no other files.",
			"workspace":    ws,
			"deliverables": []string{"note.txt"},
		})
		id, _ := submitted["task_id"].(string)
		if id == "" {
			t.Fatalf("submit %d failed: %v", i, submitted)
		}
		ids = append(ids, id)
	}

	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": ids,
		"mode":     "all",
		"timeout":  600,
	})
	if wait["timed_out"] == true {
		t.Fatalf("parallel tasks did not finish: %v", wait)
	}
	tasks, _ := wait["tasks"].([]any)
	for i, raw := range tasks {
		if state, _ := raw.(map[string]any)["state"].(string); state != "completed" {
			t.Errorf("task %d state = %s", i, state)
		}
	}
	// Every workspace ends with only the requested output.
	for i, ws := range workspaces {
		content, err := os.ReadFile(filepath.Join(ws, "note.txt"))
		if err != nil {
			t.Fatalf("task %d produced no note.txt: %v", i, err)
		}
		if string(content) != "parallel task done\n" && string(content) != "parallel task done" {
			t.Errorf("task %d note.txt = %q", i, content)
		}
		entries, err := os.ReadDir(ws)
		if err != nil {
			t.Fatalf("read workspace: %v", err)
		}
		if len(entries) != 1 {
			t.Errorf("workspace %d has stray files: %v", i, entries)
		}
	}
}
