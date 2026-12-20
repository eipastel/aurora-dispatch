//go:build integration

package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The server teaches any connecting agent to follow its tasks to the end.
func TestServerGuidesAgentsToFollowTasks(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := writeConfig(t, dir, `{
		"store": "memory",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	// 1. The connection carries the usage rule.
	init := session.InitializeResult()
	if init == nil || !strings.Contains(init.Instructions, "do NOT end your turn") {
		t.Fatalf("server instructions missing the follow-through rule: %+v", init)
	}

	ws := filepath.Join(dir, "ws")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}

	// Nothing submitted yet: waiting without ids returns immediately.
	idle := callTool(t, ctx, session, "wait_tasks", map[string]any{"timeout": 5})
	if idle["timed_out"] == true || idle["pending"] != float64(0) {
		t.Errorf("idle wait = %v", idle)
	}

	// 2. Submitting returns the next step.
	sub := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "write a hello file",
		"workspace":    filepath.ToSlash(ws) + "/",
		"deliverables": []string{"hello.txt"},
	})
	if step, _ := sub["next_step"].(string); !strings.Contains(step, "wait_tasks") {
		t.Errorf("submit next_step = %v", sub["next_step"])
	}

	// 3. wait_tasks without ids waits for this session's pending tasks.
	wait := callTool(t, ctx, session, "wait_tasks", map[string]any{"timeout": 30})
	tasks, _ := wait["tasks"].([]any)
	if len(tasks) != 1 || wait["pending"] != float64(0) {
		t.Fatalf("wait without ids = %v", wait)
	}
	if tasks[0].(map[string]any)["state"] != "completed" {
		t.Errorf("task state = %v", tasks[0])
	}
}
