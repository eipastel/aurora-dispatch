//go:build integration

package mcp_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// buildVersion compiles the server as a release of the given version.
func buildVersion(t *testing.T, version string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "aurora-dispatch.exe")
	out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", bin,
		"github.com/eipastel/aurora-dispatch/cmd/aurora-dispatch").CombinedOutput()
	if err != nil {
		t.Fatalf("build server: %v: %s", err, out)
	}
	return bin
}

// An update replaces the binary, but open sessions keep the old server.
func TestAnOutdatedSessionSaysSo(t *testing.T) {
	bin, next := buildVersion(t, "9.0.1"), buildVersion(t, "9.0.2")
	configPath := writeConfig(t, t.TempDir(), `{
		"store": "memory",
		"runner": "fake",
		"auto_update": false,
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}]
	}`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	session := connectServer(t, ctx, bin, configPath)
	defer session.Close()
	submit := func() map[string]any {
		return callTool(t, ctx, session, "submit_task", map[string]any{"instructions": "x", "workspace": t.TempDir()})
	}
	if notice, ok := submit()["update_notice"]; ok {
		t.Errorf("notice before the update: %v", notice)
	}

	// What the install scripts do: a running binary can only be renamed.
	if err := os.Rename(bin, bin+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, bin); err != nil {
		t.Fatal(err)
	}
	for tool, out := range map[string]map[string]any{
		"submit_task":  submit(),
		"setup_status": callTool(t, ctx, session, "setup_status", map[string]any{}),
		"wait_tasks":   callTool(t, ctx, session, "wait_tasks", map[string]any{}),
	} {
		notice, _ := out["update_notice"].(string)
		if !strings.Contains(notice, "9.0.2 is installed") || !strings.Contains(notice, "still runs 9.0.1") {
			t.Errorf("%s notice = %q", tool, notice)
		}
	}
}
