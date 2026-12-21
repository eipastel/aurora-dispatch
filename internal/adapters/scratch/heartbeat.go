package scratch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// heartbeatFile is the file in a run directory that its owner keeps changing.
const heartbeatFile = "heartbeat"

// Beat writes a new heartbeat value into an existing run directory. A missing
// directory is left missing.
func (r *Runs) Beat(taskID string) error {
	if err := validateID(taskID); err != nil {
		return err
	}
	value := strconv.FormatInt(time.Now().UnixNano(), 10)
	err := os.WriteFile(filepath.Join(r.base, taskID, heartbeatFile), []byte(value), 0o644)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("scratch: heartbeat: %w", err)
	}
	return nil
}

// Runs lists the run directories of every server process. Directories removed
// while listing are skipped.
func (r *Runs) Runs() ([]core.RunInfo, error) {
	entries, err := os.ReadDir(r.base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scratch: read run base: %w", err)
	}
	var runs []core.RunInfo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		run, err := r.inspect(entry.Name())
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("scratch: inspect %s: %w", entry.Name(), err)
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// inspect reads the heartbeat and the newest modification time of one run.
func (r *Runs) inspect(taskID string) (core.RunInfo, error) {
	dir := filepath.Join(r.base, taskID)
	info, err := os.Stat(dir)
	if err != nil {
		return core.RunInfo{}, err
	}
	run := core.RunInfo{TaskID: taskID, ModTime: info.ModTime()}
	files, err := os.ReadDir(dir)
	if err != nil {
		return core.RunInfo{}, err
	}
	for _, file := range files {
		if info, err := file.Info(); err == nil && info.ModTime().After(run.ModTime) {
			run.ModTime = info.ModTime()
		}
	}
	value, err := os.ReadFile(filepath.Join(dir, heartbeatFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return core.RunInfo{}, err
	}
	run.Heartbeat = string(value)
	return run, nil
}
