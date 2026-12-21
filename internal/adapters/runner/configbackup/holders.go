package configbackup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// holderPrefix names the files that record who uses a backup.
const holderPrefix = "holder-"

// addHolder records one task by its run directory and returns the record.
func addHolder(dir, runDir string) (string, error) {
	f, err := os.CreateTemp(dir, holderPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("configbackup: add holder: %w", err)
	}
	_, err = f.WriteString(runDir)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("configbackup: add holder: %w", err)
	}
	return f.Name(), nil
}

// prune removes dead holders and counts the live ones. A holder is alive
// while its run directory exists. A task runs one worker at a time, so a
// record with the caller's own run directory is left over from a crash.
func prune(dir, own string) (live int, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("configbackup: list holders: %w", err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), holderPrefix) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("configbackup: read holder: %w", err)
		}
		runDir := string(data)
		_, statErr := os.Stat(runDir)
		if (own != "" && runDir == own) || runDir == "" || errors.Is(statErr, fs.ErrNotExist) {
			if err := os.Remove(path); err != nil {
				return 0, fmt.Errorf("configbackup: drop holder: %w", err)
			}
			continue
		}
		live++
	}
	return live, nil
}
