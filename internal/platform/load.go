package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Load reads the configuration. An empty path loads the default
// configuration file, ~/.aurora-dispatch/config.json, and falls back to the
// defaults when it does not exist. An explicit path that does not exist
// also falls back to the defaults.
func Load(path string) (File, error) {
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Default(), fmt.Errorf("platform: user home: %w", err)
		}
		path = filepath.Join(home, ".aurora-dispatch", "config.json")
	}
	return loadFile(path)
}

// Default returns the built-in defaults with no models configured.
func Default() File {
	return File{Store: DefaultStore, Runner: DefaultRunner, LogLevel: DefaultLogLevel}
}

// loadFile reads one configuration file, leniently falling back to the
// defaults when it does not exist.
func loadFile(path string) (File, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return File{}, fmt.Errorf("platform: read config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return File{}, fmt.Errorf("platform: parse config: %w", err)
	}
	if cfg.Store == "" {
		cfg.Store = DefaultStore
	}
	if cfg.Runner == "" {
		cfg.Runner = DefaultRunner
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = DefaultLogLevel
	}
	return cfg, nil
}

// Save writes the configuration atomically: it writes a temporary file in
// the same directory and renames it over the target.
func Save(path string, cfg File) error {
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("platform: user home: %w", err)
		}
		path = filepath.Join(home, ".aurora-dispatch", "config.json")
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("platform: encode config: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("platform: create config dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("platform: write config: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("platform: write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("platform: write config: %w", err)
	}
	if err := replace(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("platform: replace config: %w", err)
	}
	return nil
}

// replaceWait bounds how long a file somebody is reading is tried again.
const replaceWait = 3 * time.Second

// replace renames a file over another. Windows refuses while a process has
// the target open, and every session reads the configuration often.
func replace(from, to string) error {
	deadline := time.Now().Add(replaceWait)
	for {
		err := os.Rename(from, to)
		if err == nil || !errors.Is(err, fs.ErrPermission) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// DefaultStateDir returns ~/.aurora-dispatch.
func DefaultStateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("platform: user home: %w", err)
	}
	return filepath.Join(home, ".aurora-dispatch"), nil
}
