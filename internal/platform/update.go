package platform

import (
	"context"
	"path/filepath"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/filelock"
)

// updateWait bounds the wait for another process changing the configuration.
const updateWait = 10 * time.Second

// ConfigPath says which configuration file is in use: the given one, else the
// one of the given state directory, else ~/.aurora-dispatch/config.json. The
// server and the subcommands must agree on it.
func ConfigPath(config, stateDir string) (string, error) {
	if config != "" {
		return config, nil
	}
	if stateDir == "" {
		var err error
		if stateDir, err = DefaultStateDir(); err != nil {
			return "", err
		}
	}
	return NewLayout(stateDir).ConfigFile(), nil
}

// Update loads the configuration file, changes it with mutate and saves it.
// Processes and goroutines take turns, so no change overwrites another. An
// error from mutate leaves the file as it is.
func Update(path string, mutate func(*File) error) (File, error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateWait)
	defer cancel()
	unlock, err := filelock.Acquire(ctx, filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".lock"))
	if err != nil {
		return File{}, err
	}
	defer unlock()
	cfg, err := Load(path)
	if err != nil {
		return File{}, err
	}
	if err := mutate(&cfg); err != nil {
		return File{}, err
	}
	return cfg, Save(path, cfg)
}
