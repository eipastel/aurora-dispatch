//go:build integration

// Shared helpers for the integration tests: they compile the server binary
// and drive it with a real MCP client over stdio. Every run points
// -state-dir at a fresh temp directory so tests never touch the real
// ~/.aurora-dispatch state of the machine.
package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// buildServer compiles the server binary into a temp directory.
func buildServer(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "aurora-dispatch.exe")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/eipastel/aurora-dispatch/cmd/aurora-dispatch")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build server: %v: %s", err, out)
	}
	return bin
}

// writeConfig writes a JSON configuration file and returns its path.
func writeConfig(t *testing.T, dir, json string) string {
	t.Helper()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(json), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// connectServerState starts the binary with a temp state directory and
// returns the session plus the state directory path.
func connectServerState(t *testing.T, ctx context.Context, bin, configPath string) (*mcp.ClientSession, string) {
	t.Helper()
	stateDir := t.TempDir()
	session := connectServerAt(t, ctx, bin, configPath, stateDir)
	return session, stateDir
}

// connectServerAt starts the binary with an explicit state directory.
func connectServerAt(t *testing.T, ctx context.Context, bin, configPath, stateDir string) *mcp.ClientSession {
	t.Helper()
	cmd := exec.Command(bin, "-config", configPath, "-state-dir", stateDir)
	client := mcp.NewClient(&mcp.Implementation{Name: "integration-client", Version: "0.0.1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return session
}

// connectServer starts the binary and connects a real MCP client over
// stdio.
func connectServer(t *testing.T, ctx context.Context, bin, configPath string) *mcp.ClientSession {
	t.Helper()
	session, _ := connectServerState(t, ctx, bin, configPath)
	return session
}

// callTool calls a tool and returns its decoded JSON object.
func callTool(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s call failed: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("%s returned an error: %+v", name, result.Content)
	}
	tc, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s content is not text: %T", name, result.Content[0])
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(tc.Text), &out); err != nil {
		t.Fatalf("%s output is not JSON: %v: %s", name, err, tc.Text)
	}
	return out
}

// callToolErr calls a tool expecting an error result and returns its
// {code,message} body.
func callToolErr(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any) (code, message string) {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s call failed: %v", name, err)
	}
	if !result.IsError || len(result.Content) == 0 {
		t.Fatalf("%s should have failed, got %+v", name, result)
	}
	tc, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s error content is not text: %T", name, result.Content[0])
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(tc.Text), &body); err != nil {
		t.Fatalf("%s error content is not JSON: %v: %s", name, err, tc.Text)
	}
	return body.Error.Code, body.Error.Message
}

// eventually waits until check passes or the timeout expires.
func eventually(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
