package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// errorBody is the decoded error payload of a failed tool result.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// call runs a handler directly and returns the output and the decoded error
// body when the result is an error.
func call[In any, Out any](t *testing.T, h func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error), in In) (Out, *errorBody) {
	t.Helper()
	result, out, err := h(context.Background(), &mcp.CallToolRequest{}, in)
	if err != nil {
		t.Fatalf("handler returned protocol error: %v", err)
	}
	if result == nil || !result.IsError || len(result.Content) == 0 {
		return out, nil
	}
	tc, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("error content is not text: %T", result.Content[0])
	}
	var body struct {
		Error errorBody `json:"error"`
	}
	if err := json.Unmarshal([]byte(tc.Text), &body); err != nil {
		t.Fatalf("error content is not JSON: %v: %s", err, tc.Text)
	}
	var zero Out
	return zero, &body.Error
}

func TestListModels(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	out, errBody := call(t, s.listModels, listModelsIn{})
	if errBody != nil {
		t.Fatalf("list_models failed: %+v", errBody)
	}
	if len(out.Models) != 2 {
		t.Fatalf("models = %d, want 2", len(out.Models))
	}
	if out.Models[0].ID != "cheap/a" || out.Models[0].Status != "available" {
		t.Errorf("first model = %+v", out.Models[0])
	}
	if out.Models[0].DifficultyRange.Min != "trivial" || out.Models[0].DifficultyRange.Max != "easy" {
		t.Errorf("range = %+v", out.Models[0].DifficultyRange)
	}
}

func TestSubmitTaskValidates(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	_, errBody := call(t, s.submitTask, submitTaskIn{Instructions: "x", Workspace: "relative"})
	if errBody == nil || errBody.Code != "invalid_workspace" {
		t.Fatalf("expected invalid_workspace, got %+v", errBody)
	}
	_, errBody = call(t, s.submitTask, submitTaskIn{Instructions: " ", Workspace: t.TempDir()})
	if errBody == nil || errBody.Code != "invalid_argument" {
		t.Fatalf("expected invalid_argument, got %+v", errBody)
	}
}

func TestSubmitTaskTimeLimit(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	// -18446744073 s wraps around to a positive 0.7 s as a time.Duration.
	for _, seconds := range []int64{-1, -18446744073, 86401, 18446744074} {
		if int64(int(seconds)) != seconds {
			continue // Does not fit the int of a 32-bit platform.
		}
		_, errBody := call(t, s.submitTask, submitTaskIn{Instructions: "x", Workspace: t.TempDir(), TimeLimitSeconds: int(seconds)})
		if errBody == nil || errBody.Code != "invalid_argument" {
			t.Errorf("%d s: expected invalid_argument, got %+v", seconds, errBody)
		}
	}
	out, errBody := call(t, s.submitTask, submitTaskIn{Instructions: "x", Workspace: t.TempDir(), TimeLimitSeconds: 7200})
	if errBody != nil {
		t.Fatalf("submit failed: %+v", errBody)
	}
	if _, errBody = call(t, s.waitTasks, waitTasksIn{TaskIDs: []string{out.TaskID}, Timeout: 30}); errBody != nil {
		t.Fatalf("wait failed: %+v", errBody)
	}
	if stored, err := engine.Get(context.Background(), out.TaskID); err != nil || stored.TimeLimit != 2*time.Hour {
		t.Errorf("time limit = %s, %v; want 2h", stored.TimeLimit, err)
	}
}

func TestSubmitTaskReturnsPreview(t *testing.T) {
	engine, _ := newTestEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "done"},
		Write:   map[string]string{"result.md": "# done"},
	})
	s := New(engine, testLogger())
	out, errBody := call(t, s.submitTask, submitTaskIn{
		Instructions: "write the file",
		Workspace:    t.TempDir(),
		Deliverables: []string{"result.md"},
	})
	if errBody != nil {
		t.Fatalf("submit failed: %+v", errBody)
	}
	if out.TaskID == "" || out.State != "queued" {
		t.Errorf("submit output = %+v", out)
	}
	if out.EstimatedDifficulty == "" || out.Model == "" {
		t.Errorf("preview missing: %+v", out)
	}
	// Wait for the task so the background goroutine does not outlive the
	// temp workspace.
	waited, errBody := call(t, s.waitTasks, waitTasksIn{TaskIDs: []string{out.TaskID}, Timeout: 5})
	if errBody != nil {
		t.Fatalf("wait failed: %+v", errBody)
	}
	if waited.TimedOut || waited.Tasks[0].State != "completed" {
		t.Fatalf("task did not complete: %+v", waited)
	}
}

func TestGetTaskUnknown(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	_, errBody := call(t, s.getTask, getTaskIn{TaskID: "t_missing"})
	if errBody == nil || errBody.Code != "task_not_found" {
		t.Fatalf("expected task_not_found, got %+v", errBody)
	}
}

func TestWaitTasksRejectsUnknown(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	_, errBody := call(t, s.waitTasks, waitTasksIn{TaskIDs: []string{"t_missing"}})
	if errBody == nil || errBody.Code != "task_not_found" {
		t.Fatalf("expected task_not_found, got %+v", errBody)
	}
}

func TestGetResultNotFinished(t *testing.T) {
	engine, _ := newTestEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: "slow"},
		Delay:   5 * time.Second,
	})
	s := New(engine, testLogger())
	submitted, _ := call(t, s.submitTask, submitTaskIn{
		Instructions: "slow task",
		Workspace:    t.TempDir(),
	})
	_, errBody := call(t, s.getResult, getResultIn{TaskID: submitted.TaskID})
	if errBody == nil || errBody.Code != "task_not_finished" {
		t.Fatalf("expected task_not_finished, got %+v", errBody)
	}
	_, errBody = call(t, s.cancelTask, cancelTaskIn{TaskID: submitted.TaskID})
	if errBody != nil {
		t.Fatalf("cancel failed: %+v", errBody)
	}
}

func TestErrorBodiesCarryStableCodes(t *testing.T) {
	var te *task.Error
	if !errors.As(task.ErrInvalidState, &te) || te.Code != "invalid_state" {
		t.Fatalf("sentinel broken: %v", task.ErrInvalidState)
	}
}
