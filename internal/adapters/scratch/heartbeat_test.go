package scratch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBeatChangesTheHeartbeatAndNeverCreatesTheRun(t *testing.T) {
	r := New(filepath.Join(t.TempDir(), "runs"))
	if runs, err := r.Runs(); err != nil || len(runs) != 0 {
		t.Fatalf("runs without base = %v, %v", runs, err)
	}
	if err := r.Beat("t_gone"); err != nil {
		t.Fatalf("beat of a missing run: %v", err)
	}
	if _, err := r.Prepare("t_1"); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	read := func() string {
		t.Helper()
		runs, err := r.Runs()
		if err != nil || len(runs) != 1 || runs[0].TaskID != "t_1" || runs[0].ModTime.IsZero() {
			t.Fatalf("runs = %+v, %v", runs, err)
		}
		return runs[0].Heartbeat
	}
	if got := read(); got != "" {
		t.Fatalf("heartbeat before the first beat = %q", got)
	}
	if err := r.Beat("t_1"); err != nil {
		t.Fatalf("beat: %v", err)
	}
	first := read()
	time.Sleep(20 * time.Millisecond) // Past the coarsest clock resolution.
	if err := r.Beat("t_1"); err != nil {
		t.Fatalf("beat: %v", err)
	}
	if second := read(); first == "" || second == first {
		t.Fatalf("heartbeats = %q then %q", first, second)
	}
}

func TestRunsIgnoresFiles(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "stray"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if runs, err := New(base).Runs(); err != nil || len(runs) != 0 {
		t.Fatalf("runs = %v, %v", runs, err)
	}
}
