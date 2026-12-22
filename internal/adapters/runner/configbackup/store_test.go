package configbackup

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestParallelHoldsRestoreTheOriginal(t *testing.T) {
	ws, state := t.TempDir(), t.TempDir()
	path := filepath.Join(ws, "config.json")
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		runDir := t.TempDir()
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := New(state, nil)
			h, err := s.Acquire(context.Background(), ws, runDir, []File{{Path: "config.json", Content: []byte("ours")}})
			if err != nil {
				t.Errorf("acquire: %v", err)
				return
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "ours" {
				t.Errorf("while held: %q, %v", data, err)
			}
			if _, err := h.Release(context.Background()); err != nil {
				t.Errorf("release: %v", err)
			}
		}()
	}
	wg.Wait()
	if data, err := os.ReadFile(path); err != nil || string(data) != "mine" {
		t.Errorf("after all releases: %q, %v", data, err)
	}
}

// TestSameWorkspaceThroughAnotherPath proves that two spellings of one folder
// share a backup, so the second does not take the replacement for the original.
func TestSameWorkspaceThroughAnotherPath(t *testing.T) {
	ws, state := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(ws, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	path := filepath.Join(ws, "config.json")
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, s := context.Background(), New(state, nil)
	files := []File{{Path: "config.json", Content: []byte("ours")}}
	first, err := s.Acquire(ctx, ws, t.TempDir(), files)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Acquire(ctx, link, t.TempDir(), files)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []*Hold{first, second} {
		if _, err := h.Release(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Errorf("after both releases: %q, want the original", data)
	}
}

func TestReleaseSavesFilesEditedDuringTheRun(t *testing.T) {
	ws, state := t.TempDir(), t.TempDir()
	path := filepath.Join(ws, "config.json")
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := []File{{Path: "config.json", Content: []byte("ours")}, {Path: "dot/config.json"}}
	h, err := New(state, nil).Acquire(context.Background(), ws, t.TempDir(), files)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := h.Release(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Errorf("workspace = %q, want the original", data)
	}
	if data, err := os.ReadFile(filepath.Join(saved, "config.json")); err != nil || string(data) != "edited" {
		t.Errorf("saved = %q, %v", data, err)
	}
	if err := New(state, nil).RestoreAbandoned(context.Background()); err != nil {
		t.Errorf("the saved folder confused the next pass: %v", err)
	}
	if _, err := os.Stat(saved); err != nil {
		t.Errorf("saved folder removed: %v", err)
	}
}
