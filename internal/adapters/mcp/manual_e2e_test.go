//go:build integration

package mcp_test

import (
	"context"
	"testing"
	"time"
)

// A manual model is never chosen by the router, not even when no other model
// exists, and runs when the caller forces it.
func TestManualModelRunsOnlyWhenForced(t *testing.T) {
	bin := buildServer(t)
	configPath := writeConfig(t, t.TempDir(), `{
		"store": "sqlite",
		"runner": "fake",
		"models": [{"id": "paid/m", "min": "trivial", "max": "critical", "manual": true}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session, _ := connectServerState(t, ctx, bin, configPath)
	defer session.Close()

	for _, tool := range []string{"list_models", "setup_status"} {
		models, _ := callTool(t, ctx, session, tool, map[string]any{})["models"].([]any)
		if len(models) != 1 || models[0].(map[string]any)["manual"] != true {
			t.Errorf("%s = %v, want paid/m manual", tool, models)
		}
	}
	callToolErr(t, ctx, session, "submit_task", map[string]any{"instructions": "x", "workspace": t.TempDir()})
	forced := callTool(t, ctx, session, "submit_task", map[string]any{
		"instructions": "x", "workspace": t.TempDir(), "model": "paid/m",
	})
	if forced["model"] != "paid/m" {
		t.Errorf("forced task runs on %v", forced["model"])
	}
	callTool(t, ctx, session, "wait_tasks", map[string]any{"task_ids": []any{forced["task_id"]}, "timeout": 30})
}
