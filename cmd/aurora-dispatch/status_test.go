package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
)

// blockedUsage is a usage source that answers only once released.
type blockedUsage struct {
	release chan struct{}
	err     error
}

// Read implements usagecap.Source.
func (b blockedUsage) Read(ctx context.Context) (usagecap.Reading, error) {
	select {
	case <-b.release:
		return usagecap.Reading{WeeklyPercent: 10}, b.err
	case <-ctx.Done():
		return usagecap.Reading{}, ctx.Err()
	}
}

// cappedConfig has a capped model preferred over a free one.
const cappedConfig = `{"store":"memory","runner":"fake",
	"models":[{"id":"capped/a","min":"trivial","max":"critical"},{"id":"free/b","min":"trivial","max":"critical"}],
	"accounts":{"capped":{"type":"command","command":["unused"],"limits":{"weekly_percent":35}}}}`

// blockedSession serves a wired app whose capped account cannot be read yet.
func blockedSession(t *testing.T, source blockedUsage) (context.Context, *mcp.ClientSession) {
	t.Helper()
	a, err := testApp(t, cappedConfig)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	a.guard.Add("capped", usagecap.Caps{WeeklyPercent: 35}, source)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	serverSide, clientSide := mcp.NewInMemoryTransports()
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = a.run(ctx, serverSide)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		cancel()
		<-served
	})
	return ctx, session
}

// statusReply is what the tests read of setup_status and list_models.
type statusReply struct {
	Models []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"models"`
	Accounts []struct {
		Checking bool    `json:"checking"`
		Weekly   float64 `json:"weekly_percent"`
	} `json:"accounts"`
}

// ask calls a tool and decodes its structured answer into out.
func ask(ctx context.Context, t *testing.T, session *mcp.ClientSession, tool string, args map[string]any, out any) {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("%s = %+v, %v", tool, result, err)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
}

func TestStatusAnswersWhileUsageIsRead(t *testing.T) {
	source := blockedUsage{release: make(chan struct{})}
	ctx, session := blockedSession(t, source)
	var status, list statusReply
	ask(ctx, t, session, "setup_status", nil, &status)
	ask(ctx, t, session, "list_models", nil, &list)
	for _, got := range []statusReply{status, list} {
		if got.Models[0].Status != "checking" || got.Models[1].Status != "available" {
			t.Errorf("while reading = %+v", got.Models)
		}
	}
	if len(status.Accounts) != 1 || !status.Accounts[0].Checking {
		t.Errorf("accounts = %+v", status.Accounts)
	}
	close(source.release)
	// Poll the tool: the background read ends on its own.
	for status.Accounts[0].Checking || status.Models[0].Status == "checking" {
		status = statusReply{}
		ask(ctx, t, session, "setup_status", nil, &status)
	}
	if status.Models[0].Status != "available" || status.Accounts[0].Weekly != 10 {
		t.Errorf("after the read = %+v", status)
	}
}

func TestRoutingWaitsForTheUsageAndBlocksAFailedRead(t *testing.T) {
	source := blockedUsage{release: make(chan struct{}), err: errors.New("cannot read")}
	ctx, session := blockedSession(t, source)
	workspace := t.TempDir()
	type submitted struct {
		Model string `json:"model"`
	}
	done := make(chan submitted)
	go func() {
		var out submitted
		defer func() { done <- out }()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "submit_task", Arguments: map[string]any{
			"title": "t", "instructions": "do it", "workspace": workspace, "output": []string{"code"},
		}})
		if err != nil || result.IsError {
			t.Errorf("submit_task = %+v, %v", result.Content[0], err)
			return
		}
		data, _ := json.Marshal(result.StructuredContent)
		_ = json.Unmarshal(data, &out)
	}()
	// A listing answers meanwhile; the submission is still waiting.
	var list statusReply
	ask(ctx, t, session, "list_models", nil, &list)
	select {
	case out := <-done:
		t.Fatalf("routed before the usage was read: %+v", out)
	default:
	}
	close(source.release)
	if out := <-done; out.Model != "free/b" {
		t.Errorf("model = %q, want free/b", out.Model)
	}
}
