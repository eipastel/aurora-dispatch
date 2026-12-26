package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Resuming a partial task does what is missing and keeps what was done.
func TestResumeFinishesAPartialTask(t *testing.T) {
	e, runner, _ := newEngine(t,
		runnerfake.Script{
			Outcome:    core.Outcome{Summary: "wrote it\nAURORA-STATUS: INCOMPLETE - docs; and the changelog"},
			Write:      map[string]string{"a.txt": "1"},
			Checkpoint: &task.Checkpoint{Plan: "p", Done: []string{"wrote the code"}, UpdatedAt: time.Now()},
		},
		runnerfake.Script{Outcome: core.Outcome{Summary: "all there\nAURORA-STATUS: DONE"}, Write: map[string]string{"b.txt": "2"}},
	)
	tk := submit(t, e, nil)
	if got := waitDone(t, e, tk.ID); got.State != task.StatePartial {
		t.Fatalf("state = %s (%s), want partial", got.State, got.Error)
	}
	if _, err := e.Resume(context.Background(), tk.ID, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := waitDone(t, e, tk.ID); got.State != task.StateCompleted || got.Error != "" {
		t.Fatalf("after the resume: %s (%s)", got.State, got.Error)
	}
	prompt := runner.Calls()[1].Prompt
	for _, want := range []string{"docs; and the changelog", "wrote the code"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the next worker was not told %q", want)
		}
	}
	if bundle, err := e.Result(context.Background(), tk.ID); err != nil || len(bundle.FilesChanged) != 2 {
		t.Errorf("files = %+v, %v; want both runs", bundle.FilesChanged, err)
	}
}

func TestABlockedWorkerFailsTheTask(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{Outcome: core.Outcome{Summary: "AURORA-STATUS: BLOCKED - no such branch"}})
	got := waitDone(t, e, submit(t, e, nil).ID)
	if got.State != task.StateFailed || !strings.Contains(got.Error, "no such branch") {
		t.Errorf("state = %s, error = %q", got.State, got.Error)
	}
}

// A partial result says nothing about the model, so it is not held against it.
func TestAPartialTaskIsNotInTheTrackRecord(t *testing.T) {
	e, _, _ := newEngine(t, runnerfake.Script{Outcome: core.Outcome{Summary: "x\nAURORA-STATUS: INCOMPLETE - y"}})
	waitDone(t, e, submit(t, e, nil).ID)
	models, err := e.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range models {
		for d, r := range m.TrackRecords {
			if r.Failed+r.Completed > 0 {
				t.Errorf("%s has a record for %s: %+v", m.ID, d, r)
			}
		}
	}
}
