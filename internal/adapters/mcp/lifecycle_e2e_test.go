//go:build integration

// Resume and cancel paths end to end through the real MCP transport.
package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestResumeTaskEndToEndOverMCP: a forced model reported limited pauses the
// task; resume_task moves it to another model, which completes it.
func TestResumeTaskEndToEndOverMCP(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [
			{"id": "cheap/a", "min": "trivial", "max": "critical", "status": "limited"},
			{"id": "strong/b", "min": "trivial", "max": "critical"}
		],
		"fake": {
			"steps": [
				{"model": "cheap/a", "status": "limit_hit", "detail": "quota exhausted"},
				{"model": "strong/b", "status": "completed", "summary": "resumed and finished",
				 "write": {"out.txt": "done"}}
			]
		}
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	submitted := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions":       "write the output file",
		"workspace":          ws,
		"model":              "cheap/a",
		"allow_model_switch": false,
	})
	id, _ := submitted["task_id"].(string)

	// The task waits in paused_by_limit: the forced model cannot switch.
	eventually(t, 5*time.Second, func() bool {
		got := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id})
		state, _ := got["state"].(string)
		return state == "paused_by_limit"
	})

	// list_models shows the limited status.
	models := callTool(t, ctx, session, "list_models", map[string]any{})
	list, _ := models["models"].([]any)
	statuses := map[string]string{}
	for _, raw := range list {
		m := raw.(map[string]any)
		statuses[m["id"].(string)], _ = m["status"].(string)
	}
	if statuses["cheap/a"] != "limited" || statuses["strong/b"] != "available" {
		t.Fatalf("statuses = %v", statuses)
	}

	// resume_task on another model finishes the job. The returned state may
	// already be the final one when the worker is fast.
	resumed := callTool(t, ctx, session, "resume_task", map[string]any{
		"task_id": id,
		"model":   "strong/b",
	})
	if state, _ := resumed["state"].(string); state != "running" && state != "completed" {
		t.Fatalf("resume state = %v, want running or completed", resumed["state"])
	}
	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id},
		"timeout":  30,
	})
	tasks, _ := wait["tasks"].([]any)
	if state, _ := tasks[0].(map[string]any)["state"].(string); state != "completed" {
		t.Fatalf("state = %s, want completed", state)
	}
}

// TestCancelTaskEndToEndOverMCP: a slow task is cancelled mid-flight and the
// workspace comes back pristine.
func TestCancelTaskEndToEndOverMCP(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}],
		"fake": {
			"steps": [
				{"status": "completed", "summary": "never in time",
				 "write": {"out.txt": "partial"}, "delay_ms": 8000}
			]
		}
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	submitted := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "slow task",
		"workspace":    ws,
	})
	id, _ := submitted["task_id"].(string)

	// Wait until the fake worker is mid-run, then cancel.
	eventually(t, 5*time.Second, func() bool {
		got := callTool(t, ctx, session, "get_task", map[string]any{"task_id": id})
		state, _ := got["state"].(string)
		return state == "running"
	})
	fin := callTool(t, ctx, session, "cancel_task", map[string]any{"task_id": id})
	if fin["state"] != "cancelled" {
		t.Fatalf("cancel state = %v, want cancelled", fin["state"])
	}
	// The workspace must end exactly as it started.
	entries, err := os.ReadDir(ws)
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("workspace not reverted: %v", entries)
	}
}

// TestExampleConfigRuns proves the fake-demo example works as documented.
func TestExampleConfigRuns(t *testing.T) {
	bin := buildServer(t)
	configPath, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "fake-demo", "config.json"))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatalf("example config missing: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	ws := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	submitted := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions":    "write the report in two halves",
		"difficulty_hint": "easy",
		"workspace":       ws,
		"deliverables":    []string{"report.md"},
	})
	id, _ := submitted["task_id"].(string)
	if submitted["model"] != "cheap/a" {
		t.Errorf("easy task routed to %v, want cheap/a", submitted["model"])
	}
	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{
		"task_ids": []string{id},
		"timeout":  30,
	})
	if wait["timed_out"] == true {
		t.Fatalf("example task did not finish: %v", wait)
	}
	result := callTool(t, ctx, session, "get_result", map[string]any{"task_id": id})
	handoffs, _ := result["handoffs"].([]any)
	if len(handoffs) != 1 {
		t.Fatalf("example handoffs = %v, want one", handoffs)
	}
	if _, err := os.Stat(filepath.Join(ws, "report.md")); err != nil {
		t.Errorf("deliverable missing: %v", err)
	}
}
