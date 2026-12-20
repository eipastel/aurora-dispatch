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

// An agent connects keys and caps through the setup tools alone: the change
// is applied to the running server and saved as references, never as keys.
func TestSetupToolsConfigureTheRunningServer(t *testing.T) {
	bin := buildServer(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	configPath := writeConfig(t, home, `{
		"store": "memory",
		"runner": "fake",
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()

	keysFile := filepath.Join(home, "keys.txt")
	if err := os.WriteFile(keysFile, []byte("secret-key-one\nsecret-key-two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := callTool(t, ctx, session, "set_credentials", map[string]any{
		"provider": "google", "env": "GEMINI_API_KEY", "keys_file": keysFile,
	})
	if out["keys"] != float64(2) {
		t.Fatalf("set_credentials = %v", out)
	}
	callTool(t, ctx, session, "set_account_cap", map[string]any{
		"provider": "openai", "type": "codex", "session_percent": 75, "weekly_percent": 80,
	})

	status := callTool(t, ctx, session, "setup_status", map[string]any{})
	creds, _ := status["credentials"].([]any)
	accounts, _ := status["accounts"].([]any)
	if len(creds) != 1 || creds[0].(map[string]any)["keys"] != float64(2) {
		t.Errorf("credentials = %v", creds)
	}
	if len(accounts) != 1 || accounts[0].(map[string]any)["weekly_cap_percent"] != float64(80) {
		t.Errorf("accounts = %v", accounts)
	}

	saved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "keys_file") || strings.Contains(string(saved), "secret-key") {
		t.Errorf("config must hold the file path and never a key:\n%s", saved)
	}

	// Unsafe or unsupported requests are refused.
	outside := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(outside, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := callToolErr(t, ctx, session, "set_credentials", map[string]any{"provider": "p", "env": "X_KEY", "keys_file": outside}); code == "" {
		t.Error("a keys file outside the home must be refused")
	}
	if code, _ := callToolErr(t, ctx, session, "set_account_cap", map[string]any{"provider": "p", "type": "command"}); code == "" {
		t.Error("the command account type must be refused")
	}

	// A plan turns the usage report into plain words about the plan.
	callTool(t, ctx, session, "set_plan", map[string]any{
		"provider": "cheap", "label": "Lite", "kind": "credits", "credits_budget": 1000,
		"rates": map[string]any{"cheap/a": map[string]any{"input": 3, "cache_read": 1, "output": 6}},
	})
	usage := callTool(t, ctx, session, "get_usage", map[string]any{})
	summary, _ := usage["summary"].(string)
	plans, _ := usage["plans"].([]any)
	if !strings.Contains(summary, "cheap (Lite)") || len(plans) != 1 {
		t.Errorf("usage summary = %q, plans = %v", summary, plans)
	}
}
