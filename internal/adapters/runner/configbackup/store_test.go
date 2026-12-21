package configbackup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLockExcludesOthersAndHonoursContext(t *testing.T) {
	s := New(t.TempDir(), nil)
	unlock, err := s.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.lock(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second lock: %v, want deadline", err)
	}
	unlock()
	again, err := s.lock(context.Background())
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again()
}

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
			if err := h.Release(context.Background()); err != nil {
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
	if err := errors.Join(first.Release(ctx), second.Release(ctx)); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Errorf("after both releases: %q, want the original", data)
	}
}
