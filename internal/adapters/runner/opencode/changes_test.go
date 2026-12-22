package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// The events have the shape opencode 2.6 sends for its patch tool.
func TestStreamReadsPatchesAndIgnoresFailedCalls(t *testing.T) {
	root := t.TempDir()
	quote := func(s string) string {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	file := func(name, status, hunk string) string {
		patch := fmt.Sprintf("Index: %s\n====\n--- a\n+++ b\n%s", filepath.Join(root, name), hunk)
		return fmt.Sprintf(`{"file":"elsewhere/%s","status":%q,"patch":%s}`, name, status, quote(patch))
	}
	event := func(tool, state string) string {
		return fmt.Sprintf(`{"type":"tool_use","part":{"type":"tool","tool":%q,"state":%s}}`, tool, state) + "\n"
	}
	files := strings.Join([]string{
		file("a.txt", "modified", "@@ -1,2 +1,2 @@\n one\n-two\n+three\n"),
		file("b.txt", "added", "@@ -0,0 +1,1 @@\n+hi\n"),
		file("c.txt", "deleted", "@@ -1,1 +0,0 @@\n-bye\n"),
	}, ",")
	events := event("patch", `{"status":"completed","metadata":{"metadata":{"files":[`+files+`]}}}`) +
		event("patch", `{"status":"error","error":"patch verification failed","metadata":{}}`) +
		event("edit", `{"status":"error","input":{"path":`+quote(filepath.Join(root, "never.txt"))+`,"oldString":"x","newString":"y"}}`)
	s := newStream(strings.NewReader(events), "a/b", root)
	if err := s.pump(); err != nil {
		t.Fatal(err)
	}
	out := s.outcome()
	want := []task.FileChange{{Path: "a.txt", Change: "modified"}, {Path: "b.txt", Change: "added"}, {Path: "c.txt", Change: "deleted"}}
	if fmt.Sprint(out.FilesChanged) != fmt.Sprint(want) {
		t.Errorf("files = %v, want %v", out.FilesChanged, want)
	}
	if !strings.Contains(out.Diff, "diff --git a/a.txt b/a.txt\n@@ -1,2 +1,2 @@\n one\n-two\n+three") || strings.Contains(out.Diff, root) {
		t.Errorf("diff = %q", out.Diff)
	}
}

// However the worker stopped, its files are in the workspace.
func TestFailureKeepsWhatTheWorkerDid(t *testing.T) {
	did := core.Outcome{Status: core.OutcomeCompleted, Summary: "half", Diff: "d", FilesChanged: []task.FileChange{{Path: "a.txt", Change: "added"}}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, ctx := range map[string]context.Context{"error": context.Background(), "cancelled": cancelled} {
		out, err := New(Config{}, nil).classify(ctx, core.RunnerSpec{}, did, runResult{waitErr: errors.New("exit status 1")})
		if err != nil || out.Status != core.OutcomeFailed || out.Detail == "" {
			t.Errorf("%s: outcome = %+v, %v", name, out, err)
		}
		if len(out.FilesChanged) != 1 || out.Diff != "d" || out.Summary != "half" {
			t.Errorf("%s: the worker's work was dropped: %+v", name, out)
		}
	}
}
