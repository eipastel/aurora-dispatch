//go:build integration

package mcp_test

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A shared server changes to an installed version, but never during a task.
func TestASharedServerChangesVersionWhenIdle(t *testing.T) {
	bin, next := buildVersion(t, "9.0.1"), buildVersion(t, "9.0.2")
	configPath := writeConfig(t, t.TempDir(), `{
		"store": "memory",
		"runner": "fake",
		"auto_update": false,
		"models": [{"id": "cheap/a", "min": "trivial", "max": "critical"}],
		"fake": {"steps": [{"status": "completed", "summary": "ok", "delay_ms": 12000}]}
	}`)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	server := exec.Command(bin, "-http", addr, "-config", configPath, "-state-dir", t.TempDir())
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopServer(server) })

	// connect waits for the server and returns a session and its version.
	connect := func() (*mcp.ClientSession, string) {
		for ctx.Err() == nil {
			client := mcp.NewClient(&mcp.Implementation{Name: "integration-client", Version: "0.0.1"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://" + addr}, nil)
			if err == nil {
				return session, session.InitializeResult().ServerInfo.Version
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("the server does not answer")
		return nil, ""
	}
	session, version := connect()
	if version != "9.0.1" {
		t.Fatalf("version = %s", version)
	}
	callTool(t, ctx, session, "submit_task", map[string]any{"instructions": "x", "workspace": t.TempDir()})
	if err := os.Rename(bin, bin+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, bin); err != nil {
		t.Fatal(err)
	}
	time.Sleep(7 * time.Second)
	if _, version := connect(); version != "9.0.1" {
		t.Errorf("changed to %s while a task was running", version)
	}
	for version != "9.0.2" && ctx.Err() == nil {
		time.Sleep(time.Second)
		_, version = connect()
	}
	if version != "9.0.2" {
		t.Errorf("version = %s, want 9.0.2", version)
	}
}

// stopServer ends the server and, on Windows, the version it started.
func stopServer(server *exec.Cmd) {
	if os.PathSeparator == '\\' {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(server.Process.Pid)).Run()
	}
	_ = server.Process.Kill()
	_ = server.Wait()
}
