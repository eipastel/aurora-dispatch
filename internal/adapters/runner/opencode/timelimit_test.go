package opencode

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// hangEnv turns the test binary into an opencode that never answers.
const hangEnv = "AURORA_TEST_OPENCODE_HANGS"

func TestMain(m *testing.M) {
	if os.Getenv(hangEnv) != "" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestTheTimeLimitOfTheTaskStopsTheWorker(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(hangEnv, "1")
	r := New(Config{Binary: self}, nil)
	started := time.Now()
	out, err := r.Run(context.Background(), core.RunnerSpec{
		TaskID: "t1", Model: "p/m", Workspace: t.TempDir(), RunDir: t.TempDir(), Prompt: "do it", TimeLimit: 2 * time.Second,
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
