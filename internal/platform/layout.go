package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// Layout describes the directory layout of one state directory. The
// documented layout is (ADR-0010):
//
//	~/.aurora-dispatch/
//	  config.json   operator configuration
//	  state/        SQLite store (schema versioned, migrated)
//	  usage/        (ledger lives inside the SQLite store)
//	  logs/         rotating structured log files
//	  history/      task history (index.jsonl and YYYY/MM/<task-id>.md)
//	  runs/         ephemeral run directories, deleted when tasks end
//	  harness/      originals of workspace configs replaced during runs
type Layout struct {
	// StateDir is the root of the layout.
	StateDir string
}

// NewLayout builds the layout for a state directory.
func NewLayout(stateDir string) Layout { return Layout{StateDir: stateDir} }

// ConfigFile is the configuration file path.
func (l Layout) ConfigFile() string { return filepath.Join(l.StateDir, "config.json") }

// DatabaseFile is the SQLite store path.
func (l Layout) DatabaseFile() string { return filepath.Join(l.StateDir, "state", "aurora.db") }

// LogsDir is the log directory.
func (l Layout) LogsDir() string { return filepath.Join(l.StateDir, "logs") }

// LogFile is the current log file path.
func (l Layout) LogFile() string { return filepath.Join(l.LogsDir(), "aurora.log") }

// HistoryDir is the task history directory.
func (l Layout) HistoryDir() string { return filepath.Join(l.StateDir, "history") }

// RunsDir is the ephemeral run directory base.
func (l Layout) RunsDir() string { return filepath.Join(l.StateDir, "runs") }

// HarnessDir is where the workspace harness configs are backed up while a
// run replaces them (ADR-0021).
func (l Layout) HarnessDir() string { return filepath.Join(l.StateDir, "harness") }

// legacyDatabaseFile is where the store lived before the state/ layout.
func (l Layout) legacyDatabaseFile() string {
	return filepath.Join(l.StateDir, "aurora.db")
}

// Prepare creates the directories of the layout and migrates a legacy
// database file to state/aurora.db when one exists and the new location is
// free. The migration is a rename of the database and its WAL/SHM side
// files, so no data is rewritten and a failure leaves the old files intact.
func (l Layout) Prepare() error {
	for _, dir := range []string{l.StateDir, l.LogsDir(), l.HistoryDir(), l.RunsDir()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("platform: create %s: %w", dir, err)
		}
	}
	return l.migrateLegacyDatabase()
}

// migrateLegacyDatabase moves aurora.db (+ -wal/-shm) into state/ when the
// old flat layout is in use.
func (l Layout) migrateLegacyDatabase() error {
	old := l.legacyDatabaseFile()
	if _, err := os.Stat(old); os.IsNotExist(err) {
		return nil
	}
	new := l.DatabaseFile()
	if _, err := os.Stat(new); err == nil {
		// Already migrated or a fresh store: leave the old file untouched.
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(new), 0o755); err != nil {
		return fmt.Errorf("platform: create state dir: %w", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := old + suffix
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		if err := os.Rename(src, new+suffix); err != nil {
			return fmt.Errorf("platform: migrate %s: %w", src, err)
		}
	}
	return nil
}
