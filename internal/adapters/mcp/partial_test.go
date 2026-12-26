package mcp

import (
	"strings"
	"testing"

	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestPartialTaskSaysWhatIsMissing(t *testing.T) {
	engine, _ := newTestEngine(t, runnerfake.Script{
		Outcome: core.Outcome{Summary: "wrote it\nAURORA-STATUS: INCOMPLETE - no benchmark"},
	})
	s := New(engine, testLogger())
	in := submitTaskIn{Instructions: "x", Workspace: t.TempDir(), Role: "coder", Testing: "none"}
	out, errBody := call(t, s.submitTask, in)
	if errBody != nil {
		t.Fatalf("submit failed: %+v", errBody)
	}
	if !strings.Contains(out.NextStep, "difficulty_hint") {
		t.Errorf("a guessed difficulty should be said: %q", out.NextStep)
	}
	waited, errBody := call(t, s.waitTasks, waitTasksIn{TaskIDs: []string{out.TaskID}, Timeout: 10})
	if errBody != nil {
		t.Fatalf("wait failed: %+v", errBody)
	}
	got := waited.Tasks[0]
	if got.State != "partial" || got.Missing != "no benchmark" || got.Error != "" || waited.Pending != 0 {
		t.Errorf("task = %+v, pending %d", got, waited.Pending)
	}
	if !strings.Contains(waited.NextStep, "resume_task") {
		t.Errorf("next_step = %q", waited.NextStep)
	}
	if got.Role != "coder" || got.Testing != "none" {
		t.Errorf("role = %q, testing = %q", got.Role, got.Testing)
	}
}

func TestSubmitTaskRejectsUnknownRoleAndTesting(t *testing.T) {
	engine, _ := newTestEngine(t)
	s := New(engine, testLogger())
	for _, in := range []submitTaskIn{{Role: "wizard"}, {Testing: "some"}} {
		in.Instructions, in.Workspace = "x", t.TempDir()
		if _, errBody := call(t, s.submitTask, in); errBody == nil || errBody.Code != "invalid_argument" {
			t.Errorf("%+v: expected invalid_argument, got %+v", in, errBody)
		}
	}
}
