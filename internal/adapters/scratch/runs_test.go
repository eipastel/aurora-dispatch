package scratch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestPrepareAndCleanup(t *testing.T) {
	base := filepath.Join(t.TempDir(), "runs")
	r := New(base)
	dir, err := r.Prepare("t_123")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if dir != filepath.Join(base, "t_123") {
		t.Errorf("dir = %s", dir)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := r.Cleanup("t_123"); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("run dir should be gone")
	}
	if err := r.Cleanup("t_123"); err != nil {
		t.Errorf("cleanup must be idempotent: %v", err)
	}
}

func TestPrepareRejectsBadIDs(t *testing.T) {
	r := New(t.TempDir())
	for _, id := range []string{"", "..", "a/b", `a\b`, "."} {
		if _, err := r.Prepare(id); err == nil {
			t.Errorf("Prepare(%q) should fail", id)
		}
	}
}

func TestCheckpointRoundTrip(t *testing.T) {
	base := t.TempDir()
	r := New(base)
	if _, err := r.Prepare("t_1"); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, ok, err := r.ReadCheckpoint("t_1"); ok || err != nil {
		t.Fatalf("no checkpoint expected, got %v %v", ok, err)
	}
	want := task.Checkpoint{Plan: "p", Done: []string{"a"}, UpdatedAt: time.Now().Truncate(time.Second)}
	if err := WriteCheckpointFile(filepath.Join(base, "t_1", "checkpoint.json"), want); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, ok, err := r.ReadCheckpoint("t_1")
	if err != nil || !ok {
		t.Fatalf("read: %v %v", ok, err)
	}
	if got.Plan != "p" || len(got.Done) != 1 {
		t.Errorf("checkpoint = %+v", got)
	}
}
