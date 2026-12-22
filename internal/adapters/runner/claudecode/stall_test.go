package claudecode

import (
	"context"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestASilentWorkerIsStopped(t *testing.T) {
	t.Setenv("FAKE_MODE", "cap") // Prints one line, then sleeps for a minute.
	r := New(Config{Binary: fakeBinary(t), Accounts: map[string]string{"c": ""}, StallTimeout: 2 * time.Second}, nil)
	started := time.Now()
	out, err := r.Run(context.Background(), core.RunnerSpec{
		TaskID: "t1", Model: "c/m", Workspace: t.TempDir(), RunDir: t.TempDir(), Prompt: "do it",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != core.OutcomeFailed || !out.Stalled || out.Transient || out.Detail != "worker stopped: no output for 2s" {
		t.Errorf("outcome = %s, stalled %t: %s", out.Status, out.Stalled, out.Detail)
	}
	if took := time.Since(started); took > 40*time.Second {
		t.Errorf("the worker ran for %s", took)
	}
}
