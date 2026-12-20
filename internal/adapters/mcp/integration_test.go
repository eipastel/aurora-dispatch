//go:build integration

// The M0 gate: a real MCP client calls list_models over stdio.
package mcp_test

import (
	"context"
	"testing"
	"time"
)

func TestListModelsOverStdio(t *testing.T) {
	bin := buildServer(t)
	configPath := writeConfig(t, t.TempDir(), `{
		"store": "memory",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "easy"}]
	}`)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	out := callTool(t, ctx, session, "list_models", map[string]any{})
	models, _ := out["models"].([]any)
	if len(models) != 1 {
		t.Fatalf("models = %v", models)
	}
	m := models[0].(map[string]any)
	if m["id"] != "cheap/a" || m["status"] != "available" {
		t.Errorf("model = %v", m)
	}
	rng, _ := m["difficulty_range"].(map[string]any)
	if rng["min"] != "trivial" || rng["max"] != "easy" {
		t.Errorf("range = %v", rng)
	}
}
