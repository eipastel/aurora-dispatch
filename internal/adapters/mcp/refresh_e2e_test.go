//go:build integration

package mcp_test

import (
	"context"
	"testing"
	"time"
)

// Two sessions share one configuration: a model added in one must be usable
// in the other at once, without opening it again.
func TestAModelAddedInOneSessionIsUsableInAnother(t *testing.T) {
	bin := buildServer(t)
	configPath := writeConfig(t, t.TempDir(), `{
		"store": "sqlite",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	one, stateDir := connectServerState(t, ctx, bin, configPath)
	defer one.Close()
	two := connectServerAt(t, ctx, bin, configPath, stateDir)
	defer two.Close()

	// An account of type claude needs no harness to validate the model id.
	callTool(t, ctx, one, "set_account_cap", map[string]any{"provider": "friend", "type": "claude", "config_dir": t.TempDir()})
	callTool(t, ctx, one, "add_model", map[string]any{"id": "friend/new", "min": "trivial", "max": "critical"})

	models, _ := callTool(t, ctx, two, "list_models", map[string]any{})["models"].([]any)
	if len(models) != 2 {
		t.Fatalf("the other session lists %v", models)
	}
	callTool(t, ctx, two, "remove_model", map[string]any{"id": "cheap/a"})
	code, _ := callToolErr(t, ctx, one, "submit_task", map[string]any{
		"instructions": "x", "workspace": t.TempDir(), "model": "cheap/a",
	})
	if code != "model_not_found" {
		t.Errorf("submit on a model removed elsewhere = %q", code)
	}
}
