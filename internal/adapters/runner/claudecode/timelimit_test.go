package claudecode

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestTheTimeLimitOfTheTaskStopsTheWorker(t *testing.T) {
	t.Setenv("FAKE_MODE", "cap") // Sleeps for a minute; nothing observes the cap.
	r := New(Config{Binary: fakeBinary(t), Accounts: map[string]string{"c": ""}}, nil)
	started := time.Now()
	out, err := r.Run(context.Background(), core.RunnerSpec{
		TaskID: "t1", Model: "c/m", Workspace: t.TempDir(), RunDir: t.TempDir(), Prompt: "do it", TimeLimit: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != core.OutcomeTimedOut || !strings.Contains(out.Detail, "time limit of 2s") {
		t.Errorf("outcome = %s: %s", out.Status, out.Detail)
	}
	if took := time.Since(started); took > 40*time.Second {
		t.Errorf("the worker ran for %s", took)
	}
}
