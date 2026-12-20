//go:build integration

// The models CLI against the compiled binary: discover, add, list — and the
// server then serves with exactly that catalog. Needs the opencode CLI in
// PATH (no model calls, no credentials).
package mcp_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModelsCLIAndEmptyServer(t *testing.T) {
	bin := buildServer(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")

	// 1. Without any model, submit_task fails with no_models_configured and
	//    list_models answers with an empty list.
	emptyConfig := writeConfig(t, dir, `{"store": "memory", "runner": "fake"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, emptyConfig)
	code, message := callToolErr(t, ctx, session, "submit_task", map[string]any{
		"instructions": "x",
		"workspace":    t.TempDir(),
	})
	if code != "no_models_configured" || !strings.Contains(message, "models add") {
		t.Fatalf("submit without models: code=%s message=%s", code, message)
	}
	models := callTool(t, ctx, session, "list_models", map[string]any{})
	if listed, _ := models["models"].([]any); len(listed) != 0 {
		t.Fatalf("list_models = %v, want empty", listed)
	}
	session.Close()

	if _, err := exec.LookPath("opencode"); err != nil {
		t.Skip("opencode not in PATH; skipping the model catalog discovery test")
	}

	// 2. models add validates against the harness listing.
	add := exec.Command(bin, "models", "add", "openrouter/z-ai/glm-5.3-flash",
		"--min", "trivial", "--max", "critical", "-config", configPath, "-state-dir", dir)
	out, err := add.CombinedOutput()
	if err != nil {
		t.Fatalf("models add: %v: %s", err, out)
	}
	// A bogus id must be rejected against the same listing.
	bad := exec.Command(bin, "models", "add", "ghost/definitely-not-a-model",
		"--min", "trivial", "--max", "easy", "-config", configPath, "-state-dir", dir)
	if out, err := bad.CombinedOutput(); err == nil {
		t.Fatalf("bogus model accepted: %s", out)
	}
	// 3. models list shows the saved catalog.
	list := exec.Command(bin, "models", "list", "-config", configPath, "-state-dir", dir)
	out, err = list.CombinedOutput()
	if err != nil {
		t.Fatalf("models list: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "openrouter/z-ai/glm-5.3-flash") {
		t.Fatalf("models list output: %s", out)
	}
	// 4. The running server now serves with the saved catalog.
	session2, _ := connectServerState(t, ctx, bin, configPath)
	defer session2.Close()
	models = callTool(t, ctx, session2, "list_models", map[string]any{})
	listed, _ := models["models"].([]any)
	if len(listed) != 1 {
		t.Fatalf("list_models = %v", listed)
	}
	m := listed[0].(map[string]any)
	if m["id"] != "openrouter/z-ai/glm-5.3-flash" || m["status"] != "available" {
		t.Fatalf("model = %v", m)
	}
}
