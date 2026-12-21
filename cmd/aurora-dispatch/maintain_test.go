package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/configbackup"
)

func TestMaintenanceRunsUntilStopped(t *testing.T) {
	var runs atomic.Int64
	failing := func(context.Context) error { return errors.New("boom") }
	counting := func(context.Context) error { runs.Add(1); return nil }
	stop := startMaintenance(context.Background(), time.Millisecond, slog.New(slog.DiscardHandler), failing, counting)
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	stop()
	after := runs.Load()
	if after < 3 {
		t.Fatalf("runs = %d, want at least 3 despite the failing step", after)
	}
	time.Sleep(10 * time.Millisecond)
	if runs.Load() != after {
		t.Error("maintenance still running after stop")
	}
}

func TestEveryLimitsAStepToOncePerPeriod(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	runs := 0
	step := every(24*time.Hour, func() time.Time { return now }, func(context.Context) error { runs++; return nil })
	for _, advance := range []time.Duration{0, time.Hour, 23 * time.Hour, time.Minute} {
		now = now.Add(advance)
		if err := step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if runs != 2 {
		t.Fatalf("runs = %d, want 2", runs)
	}
}

// TestMaintenanceRestoresWorkspacesOfDeadServers proves the wiring of the
// durable harness backup: the run directory is gone, so the original returns.
func TestMaintenanceRestoresWorkspacesOfDeadServers(t *testing.T) {
	a, err := testApp(t, `{"store":"memory"}`)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(func() { _ = a.engine.Shutdown(context.Background()) })
	workspace, runDir := t.TempDir(), filepath.Join(t.TempDir(), "t_dead")
	path := filepath.Join(workspace, "opencode.json")
	if err := errors.Join(os.Mkdir(runDir, 0o755), os.WriteFile(path, []byte("mine"), 0o644)); err != nil {
		t.Fatal(err)
	}
	backups := configbackup.New(a.layout.HarnessDir(), nil)
	files := []configbackup.File{{Path: "opencode.json", Content: []byte("ours")}}
	if _, err := backups.Acquire(context.Background(), workspace, runDir, files); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(runDir); err != nil {
		t.Fatal(err)
	}
	for _, step := range a.maintenanceSteps() {
		if err := step(context.Background()); err != nil {
			t.Fatalf("step: %v", err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "mine" {
		t.Fatalf("opencode.json = %q, %v; want the original", data, err)
	}
}
