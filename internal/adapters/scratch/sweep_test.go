package scratch

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSweepStaleRemovesLeaks proves ADR-0014: directories not tied to an
// active task are removed, active ones are kept.
func TestSweepStaleRemovesLeaks(t *testing.T) {
	base := filepath.Join(t.TempDir(), "runs")
	r := New(base)
	for _, id := range []string{"t_stale1", "t_stale2", "t_active"} {
		if _, err := r.Prepare(id); err != nil {
			t.Fatalf("prepare %s: %v", id, err)
		}
		if err := os.WriteFile(filepath.Join(base, id, "checkpoint.json"), []byte("{}"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	removed, err := r.SweepStale(map[string]bool{"t_active": true})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	if _, err := os.Stat(filepath.Join(base, "t_stale1")); !os.IsNotExist(err) {
		t.Error("stale directory should be removed")
	}
	if _, err := os.Stat(filepath.Join(base, "t_active")); err != nil {
		t.Error("active directory must be kept")
	}
}

// TestSweepStaleWithoutBase proves sweeping an absent directory is safe.
func TestSweepStaleWithoutBase(t *testing.T) {
	r := New(filepath.Join(t.TempDir(), "missing", "runs"))
	removed, err := r.SweepStale(nil)
	if err != nil || removed != 0 {
		t.Fatalf("sweep = %d, %v", removed, err)
	}
}
