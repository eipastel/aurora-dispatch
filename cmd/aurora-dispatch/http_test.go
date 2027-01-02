package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callText calls a tool and returns the text of its result.
func callText(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("%s = %+v, %v", name, result, err)
	}
	return result.Content[0].(*mcp.TextContent).Text
}

func TestSharedServerKeepsSessionsApart(t *testing.T) {
	a, err := testApp(t, `{"store":"sqlite","runner":"fake","auto_update":false,
		"models":[{"id":"cheap/a","min":"trivial","max":"critical"}]}`)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	listener, err := listenLocal("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + listener.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- a.runHTTP(ctx, listener) }()

	connect := func() *mcp.ClientSession {
		client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url}, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		return session
	}
	first, second := connect(), connect()
	var submitted struct {
		TaskID string `json:"task_id"`
	}
	text := callText(t, first, "submit_task", map[string]any{"instructions": "x", "workspace": t.TempDir()})
	if err := json.Unmarshal([]byte(text), &submitted); err != nil || submitted.TaskID == "" {
		t.Fatalf("submit_task = %s, %v", text, err)
	}
	if out := callText(t, second, "wait_tasks", nil); strings.Contains(out, submitted.TaskID) {
		t.Errorf("another session waited for the task: %s", out)
	}
	if out := callText(t, second, "list_tasks", nil); !strings.Contains(out, submitted.TaskID) {
		t.Errorf("another session does not list the task: %s", out)
	}
	_ = second.Close()
	if out := callText(t, first, "wait_tasks", nil); !strings.Contains(out, submitted.TaskID) {
		t.Errorf("the session lost its task: %s", out)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "https://example.com")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Errorf("a web page got %d, want 403", response.StatusCode)
	}

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("runHTTP = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestSharedServerListensOnlyOnLoopback(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", ":0", "192.0.2.1:0", "localhost:0", "127.0.0.1"} {
		if listener, err := listenLocal(addr); err == nil {
			_ = listener.Close()
			t.Errorf("listenLocal(%q) was accepted", addr)
		}
	}
}
