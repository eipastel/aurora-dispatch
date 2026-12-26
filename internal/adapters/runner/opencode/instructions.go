package opencode

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// rulesFile writes the worker rules where opencode reads them and returns the
// path. Tasks in one workspace share the opencode configuration, so the file
// must outlive every one of them: it stays in the state directory, named by
// its content's version so servers of two versions never swap it.
func (r *Runner) rulesFile(spec core.RunnerSpec) (string, error) {
	path := filepath.Join(cmp.Or(r.stateDir, spec.RunDir), "worker-rules-"+core.WorkerInstructionsID()+".md")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("opencode: worker rules: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("opencode: worker rules: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "worker-rules-*.tmp")
	if err != nil {
		return "", fmt.Errorf("opencode: worker rules: %w", err)
	}
	_, err = tmp.WriteString(core.WorkerInstructions)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		err = errors.Join(err, os.Remove(tmp.Name()))
		// Windows refuses to replace a file another task is reading: that task
		// needed the same rules, so they are already there.
		if _, statErr := os.Stat(path); statErr != nil {
			return "", fmt.Errorf("opencode: worker rules: %w", err)
		}
	}
	return path, nil
}
