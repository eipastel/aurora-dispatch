package platform

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/eipastel/aurora-dispatch/internal/adapters/store/sqlite"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := Default()
	cfg.Models = []ModelFile{{ID: "openrouter/z-ai/glm-5.3-flash", Min: "trivial", Max: "critical", MaxConcurrent: 2}}
	cfg.HistoryRetentionDays = intPtr(30)
	if err := Save(path, cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Models) != 1 || loaded.Models[0].ID != "openrouter/z-ai/glm-5.3-flash" {
		t.Errorf("models = %+v", loaded.Models)
	}
	if loaded.HistoryRetention() != 30 {
		t.Errorf("history retention = %d", loaded.HistoryRetention())
	}
	// The write left no temporary files behind.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Errorf("dir = %v", entries)
	}
}

func TestLoadMissingFileFallsBackToDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Models) != 0 {
		t.Errorf("defaults must contain no models, got %+v", cfg.Models)
	}
	if cfg.Store != DefaultStore || cfg.Runner != DefaultRunner {
		t.Errorf("defaults = %+v", cfg)
	}
}

func intPtr(v int) *int { return &v }

func TestLayoutMigratesLegacyDatabase(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "aurora.db")
	db, err := sql.Open("sqlite", legacy)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, state TEXT, data TEXT, updated_at TEXT)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO tasks (id, state, data, updated_at) VALUES ('t_legacy', 'completed', '{}', 'x')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	layout := NewLayout(dir)
	if err := layout.Prepare(); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := os.Stat(layout.DatabaseFile()); err != nil {
		t.Fatalf("database not migrated: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Error("legacy database file should be gone after the move")
	}
	// A second Prepare is idempotent.
	if err := layout.Prepare(); err != nil {
		t.Fatalf("second prepare: %v", err)
	}
}

func TestRotatingWriterRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "aurora.log")
	w, err := NewRotatingWriter(path, 64, 2)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	for i := 0; i < 40; i++ {
		if _, err := w.Write([]byte("012345678901234567890123456789012345678901234567890\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// The current file stays small and at most two backups exist.
	info, err := os.Stat(path)
	if err != nil || info.Size() > 128 {
		t.Fatalf("log size = %v", info)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) > 3 {
		t.Errorf("too many log files: %v", entries)
	}
	found := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".1") {
			found = true
		}
	}
	if !found {
		t.Errorf("no rotated backup present: %v", entries)
	}
}

func TestValidateCredentialsNeedEnv(t *testing.T) {
	f := File{Store: "memory", Runner: "fake", Credentials: map[string]CredentialFile{
		"google": {KeysFile: "keys.txt"},
	}}
	if err := f.Validate(); err == nil {
		t.Error("credentials with keys but no env must be rejected")
	}
	f.Credentials["google"] = CredentialFile{Env: "GEMINI_API_KEY", KeysFile: "keys.txt"}
	if err := f.Validate(); err != nil {
		t.Errorf("valid credentials rejected: %v", err)
	}
}

// startup_timeout_seconds was removed: files that still set it must load.
func TestLoadIgnoresRemovedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"opencode": {"binary": "oc", "startup_timeout_seconds": 60}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.OpenCode.Binary != "oc" {
		t.Errorf("opencode = %+v, err = %v", cfg.OpenCode, err)
	}
}

func TestValidateRefusesACheckingModel(t *testing.T) {
	cfg := Default()
	cfg.Models = []ModelFile{{ID: "a/b", Min: "trivial", Max: "easy", Status: "checking"}}
	if err := cfg.Validate(); err == nil {
		t.Error("checking is not a status that can be declared")
	}
}
