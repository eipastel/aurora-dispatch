//go:build integration

// The M1 gate: submit tasks through the real MCP transport, wait for them
// and read results, with fakes standing in for AI.
package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEndToEndWithFakes(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [
			{"id": "cheap/a", "min": "trivial", "max": "easy"},
			{"id": "strong/b", "min": "medium", "max": "critical"}
		]
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	// The tools/list catalog shows every contract tool.
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	want := map[string]bool{
		"submit_task": false, "get_task": false, "list_tasks": false,
		"wait_tasks": false, "get_result": false, "cancel_task": false,
		"resume_task": false, "list_models": false,
	}
	for _, tool := range tools.Tools {
		if _, ok := want[tool.Name]; ok {
			want[tool.Name] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %s not listed", name)
		}
	}

	ws1 := filepath.Join(dir, "ws1")
	ws2 := filepath.Join(dir, "ws2")
	for _, ws := range []string{ws1, ws2} {
		if err := os.MkdirAll(ws, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}

	// Submit two tasks with different difficulty hints.
	first := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "write a hello file",
		"workspace":    ws1,
		"output":       []string{"code"},
		"title":        "hello",
		"deliverables": []string{"hello.txt"},
	})
	second := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions":    "write a bye file",
		"workspace":       ws2,
		"output":          []string{"docs"},
		"difficulty_hint": "easy",
		"deliverables":    []string{"bye.txt"},
	})
	id1, _ := first["task_id"].(string)
	id2, _ := second["task_id"].(string)
	if id1 == "" || id2 == "" {
		t.Fatalf("submit did not return task ids: %v %v", first, second)
	}
	if first["state"] != "queued" {
		t.Errorf("submit state = %v, want queued", first["state"])
	}
	if first["estimated_difficulty"] == "" || first["model"] == "" {
		t.Errorf("submit preview incomplete: %v", first)
	}

	// Wait for both.
	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id1, id2},
		"mode":     "all",
		"timeout":  30,
	})
	if wait["timed_out"] == true {
		t.Fatalf("tasks did not finish: %v", wait)
	}
	tasks, _ := wait["tasks"].([]any)
	if len(tasks) != 2 {
		t.Fatalf("wait returned %d tasks", len(tasks))
	}
	for _, raw := range tasks {
		tt := raw.(map[string]any)
		if tt["state"] != "completed" {
			t.Errorf("task state = %v, want completed", tt["state"])
		}
	}

	// Read one result.
	result := callTool(t, ctx, session, "get_result", map[string]any{"task_id": id1})
	if result["summary"] == "" {
		t.Errorf("empty summary: %v", result["summary"])
	}
	changed, _ := result["files_changed"].([]any)
	if len(changed) != 1 {
		t.Fatalf("files_changed = %v", changed)
	}
	fc := changed[0].(map[string]any)
	if fc["path"] != "hello.txt" || fc["change"] != "added" {
		t.Errorf("file change = %v", fc)
	}
	docs, _ := result["documents"].([]any)
	if len(docs) != 1 || docs[0].(map[string]any)["path"] != "hello.txt" {
		t.Errorf("documents = %v", docs)
	}
	if _, sent := docs[0].(map[string]any)["content"]; sent {
		t.Error("document content returned without being asked for")
	}
	full := callTool(t, ctx, session, "get_result", map[string]any{"task_id": id1, "include": []string{"diff", "documents"}})
	docs, _ = full["documents"].([]any)
	if len(docs) != 1 || docs[0].(map[string]any)["content"] == nil || full["diff"] == nil {
		t.Errorf("contents missing although asked for: %v", full)
	}
	if usage, _ := result["usage"].([]any); len(usage) != 1 {
		t.Errorf("usage = %v", usage)
	}
	if handoffs, _ := result["handoffs"].([]any); len(handoffs) != 0 {
		t.Errorf("handoffs = %v", handoffs)
	}

	// A third task finishes instantly with the default fake; get_result on a
	// finished task works, and cancelling a finished task is invalid per the
	// contract.
	third := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "quick task",
		"workspace":    ws1,
	})
	id3, _ := third["task_id"].(string)
	wait3 := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id3},
		"timeout":  30,
	})
	if wait3["timed_out"] == true {
		t.Fatalf("third task did not finish: %v", wait3)
	}
	code, _ := callToolErr(t, ctx, session, "cancel_task", map[string]any{"task_id": id3})
	if code != "invalid_state" {
		t.Fatalf("cancel error code = %s, want invalid_state", code)
	}
	list := callTool(t, ctx, session, "list_tasks", map[string]any{"state": "completed"})
	tasks, _ = list["tasks"].([]any)
	if len(tasks) != 3 {
		t.Fatalf("list completed = %d tasks, want 3", len(tasks))
	}
	// get_task shows the summary.
	got := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id1})
	if got["task_id"] != id1 || got["title"] != "hello" {
		t.Errorf("get_task = %v", got)
	}
	// Unknown ids carry stable codes.
	code, _ = callToolErr(t, ctx, session, "get_task", map[string]any{"task_id": "t_missing"})
	if code != "task_not_found" {
		t.Errorf("get_task error code = %s, want task_not_found", code)
	}
}
