// Package scratch owns the runtime directories of tasks under the state
// directory, outside any workspace, and removes them when tasks end.
package scratch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Runs manages run directories below a base directory, by default
// ~/.aurora-dispatch/runs.
type Runs struct {
	base string
}

// New returns a Runs rooted at base.
func New(base string) *Runs { return &Runs{base: base} }

// DefaultBase returns ~/.aurora-dispatch/runs for the current user.
func DefaultBase() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("scratch: user home: %w", err)
	}
	return filepath.Join(home, ".aurora-dispatch", "runs"), nil
}

// Prepare creates the run directory of a task and returns its path.
func (r *Runs) Prepare(taskID string) (string, error) {
	if err := validateID(taskID); err != nil {
		return "", err
	}
	dir := filepath.Join(r.base, taskID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("scratch: create run dir: %w", err)
	}
	return dir, nil
}

// Cleanup removes the run directory of a task. It is safe to call twice.
func (r *Runs) Cleanup(taskID string) error {
	if err := validateID(taskID); err != nil {
		return err
	}
	dir := filepath.Join(r.base, taskID)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("scratch: remove run dir: %w", err)
	}
	return nil
}

// ReadCheckpoint returns the newest checkpoint the worker wrote in the
// task's run directory, if any.
func (r *Runs) ReadCheckpoint(taskID string) (task.Checkpoint, bool, error) {
	if err := validateID(taskID); err != nil {
		return task.Checkpoint{}, false, err
	}
	path := filepath.Join(r.base, taskID, "checkpoint.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return task.Checkpoint{}, false, nil
		}
		return task.Checkpoint{}, false, fmt.Errorf("scratch: read checkpoint: %w", err)
	}
	// Tolerate a file caught mid-write: parse the longest valid JSON prefix.
	cp, parseErr := task.ParseCheckpoint(data)
	if parseErr != nil {
		return task.Checkpoint{}, false, nil
	}
	return cp, true, nil
}

// SweepStale removes run directories that do not belong to an active task.
// It runs at server startup, when no task of this server is active yet:
// leftover directories are leaks from a previous process that exited without
// finishing its tasks. Active task ids (normally empty at startup) are
// protected.
func (r *Runs) SweepStale(active map[string]bool) (int, error) {
	entries, err := os.ReadDir(r.base)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("scratch: read run base: %w", err)
	}
	removed := 0
	for _, entry := range entries {
		if active[entry.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(r.base, entry.Name())); err != nil {
			return removed, fmt.Errorf("scratch: sweep %s: %w", entry.Name(), err)
		}
		removed++
	}
	return removed, nil
}

// WriteCheckpointFile writes a checkpoint JSON file, the way tests and
// workers produce one.
func WriteCheckpointFile(path string, cp task.Checkpoint) error {
	data, err := cp.Marshal()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("scratch: create checkpoint dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("scratch: write checkpoint: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("scratch: rename checkpoint: %w", err)
	}
	return nil
}

// validateID rejects task ids that could escape the base directory.
func validateID(id string) error {
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." {
		return fmt.Errorf("scratch: invalid task id %q", id)
	}
	return nil
}
