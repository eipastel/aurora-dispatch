// Package platform loads configuration and sets up logging. Configuration
// is parsed here once and injected into the core; nothing deeper reads the
// environment or files.
package platform

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// File is the on-disk configuration of aurora-dispatch.
type File struct {
	// StateDir is where runtime state lives, default ~/.aurora-dispatch.
	StateDir string `json:"state_dir,omitempty"`
	// Store selects the store adapter: sqlite or memory.
	Store string `json:"store,omitempty"`
	// RetentionSeconds is how long result bundles are kept, default 86400.
	RetentionSeconds *int `json:"retention_seconds,omitempty"`
	// Models lists the models the router may choose, in preference order.
	// Empty by default: models are added with aurora-dispatch models add.
	Models []ModelFile `json:"models"`
	// Runner selects the runner adapter: fake or opencode.
	Runner string `json:"runner,omitempty"`
	// OpenCode configures the opencode runner adapter.
	OpenCode OpenCodeFile `json:"opencode,omitempty"`
	// Fake configures scripted fake workers, for demos and tests without a
	// model. Nil means the default fake behavior.
	Fake *FakeFile `json:"fake,omitempty"`
	// LogLevel is the slog level: debug, info, warn or error.
	LogLevel string `json:"log_level,omitempty"`
	// LogMaxSizeMB bounds the log file size before rotation, default 10.
	LogMaxSizeMB *int `json:"log_max_size_mb,omitempty"`
	// LogMaxBackups is how many rotated log files are kept, default 3.
	LogMaxBackups *int `json:"log_max_backups,omitempty"`
	// HistoryRetentionDays is how long task history files are kept,
	// default 90.
	HistoryRetentionDays *int `json:"history_retention_days,omitempty"`
	// Credentials lists, per provider, where its API keys come from. Keys are
	// referenced, never stored in this file.
	Credentials map[string]CredentialFile `json:"credentials,omitempty"`
	// LimitCooldownMinutes is how long a rate-limited key or provider rests
	// before it is tried again, default 15.
	LimitCooldownMinutes *int `json:"limit_cooldown_minutes,omitempty"`
	// AccountLimitCooldownMinutes is how long every model of a provider rests
	// after its subscription account hit its usage limit, default 60.
	AccountLimitCooldownMinutes *int `json:"account_limit_cooldown_minutes,omitempty"`
	// Accounts declares subscription accounts with hard usage caps, keyed by
	// the provider part of the model ids they serve. A provider that is not
	// listed has no cap.
	Accounts map[string]AccountFile `json:"accounts,omitempty"`
	// Plans describes how each provider is billed (credits, subscription),
	// so usage reports can say how much of a plan a session consumed.
	Plans map[string]PlanFile `json:"plans,omitempty"`
}

// AccountFile declares one capped subscription account.
type AccountFile struct {
	// Type says how the account is used and its usage read: "claude" runs
	// workers on a Claude Code login and reads its usage, "codex" caps the
	// ChatGPT login that opencode uses (usage from the Codex session logs),
	// and "command" caps any account whose usage a command prints.
	Type string `json:"type"`
	// ConfigDir is the CLAUDE_CONFIG_DIR of a claude account.
	ConfigDir string `json:"config_dir,omitempty"`
	// ProbeModel is the model of the small request that reads a claude
	// account's usage; empty means the account's default model.
	ProbeModel string `json:"probe_model,omitempty"`
	// Command prints {"session_percent": n, "weekly_percent": n} for a
	// command account.
	Command []string `json:"command,omitempty"`
	// Limits are the hard caps; a missing value means no cap for that window.
	Limits LimitsFile `json:"limits"`
}

// LimitsFile holds the hard caps of an account, in percent of its window.
type LimitsFile struct {
	// SessionPercent caps the short (about five hours) window.
	SessionPercent float64 `json:"session_percent,omitempty"`
	// WeeklyPercent caps the weekly window.
	WeeklyPercent float64 `json:"weekly_percent,omitempty"`
}

// CredentialFile says where the API keys of one provider are read from.
type CredentialFile struct {
	// Env is the environment variable the harness reads the provider key
	// from, for example GEMINI_API_KEY. Required when keys are listed.
	Env string `json:"env"`
	// KeysFile is a text file with one key per line. Blank lines and lines
	// starting with # are ignored.
	KeysFile string `json:"keys_file,omitempty"`
	// KeysEnv lists environment variables that each hold one key.
	KeysEnv []string `json:"keys_env,omitempty"`
}

// ModelFile declares one model.
type ModelFile struct {
	// ID is <provider>/<model>.
	ID string `json:"id"`
	// Min is the easiest difficulty routed to this model.
	Min string `json:"min"`
	// Max is the hardest difficulty routed to this model.
	Max string `json:"max"`
	// MaxConcurrent bounds the provider queue; 0 means unlimited.
	MaxConcurrent int `json:"max_concurrent,omitempty"`
	// Status optionally marks the model limited or unavailable, for
	// operators pausing a model. Default available.
	Status string `json:"status,omitempty"`
}

// OpenCodeFile configures the opencode runner.
type OpenCodeFile struct {
	// Binary is the opencode executable, default "opencode" from PATH.
	Binary string `json:"binary,omitempty"`
	// Agent is the agent name the runner defines, default "aurora".
	Agent string `json:"agent,omitempty"`
	// StartupTimeoutSeconds bounds process startup, default 60.
	StartupTimeoutSeconds *int `json:"startup_timeout_seconds,omitempty"`
	// MaxSteps caps the agent steps of one worker run, default 150.
	MaxSteps int `json:"max_steps,omitempty"`
	// TaskTimeoutSeconds caps the wall-clock time of one worker run, default 3600.
	TaskTimeoutSeconds int `json:"task_timeout_seconds,omitempty"`
}

// FakeFile scripts the fake runner.
type FakeFile struct {
	// Steps are consumed in order per worker execution; the last step
	// repeats.
	Steps []FakeStep `json:"steps"`
}

// FakeStep is one scripted fake worker execution.
type FakeStep struct {
	// Model selects the step by model id; empty matches any model.
	Model string `json:"model,omitempty"`
	// Status is completed, limit_hit or failed. Default completed.
	Status string `json:"status,omitempty"`
	// Summary is the worker's final message.
	Summary string `json:"summary,omitempty"`
	// Detail explains failures or limits.
	Detail string `json:"detail,omitempty"`
	// Write maps workspace-relative paths to file contents.
	Write map[string]string `json:"write,omitempty"`
	// Checkpoint is written to the run dir before returning.
	Checkpoint *FakeCheckpoint `json:"checkpoint,omitempty"`
	// DelayMS simulates work.
	DelayMS int `json:"delay_ms,omitempty"`
}

// FakeCheckpoint is the scripted checkpoint payload.
type FakeCheckpoint struct {
	Plan         string   `json:"plan"`
	Done         []string `json:"done"`
	FilesTouched []string `json:"files_touched"`
	Remaining    []string `json:"remaining"`
	Note         string   `json:"note"`
}

// Defaults applied when the file or a field is missing.
const (
	// DefaultStore is the persistent store.
	DefaultStore = "sqlite"
	// DefaultRunner is the real harness.
	DefaultRunner = "opencode"
	// DefaultRetentionSeconds keeps results for one day.
	DefaultRetentionSeconds = 86400
	// DefaultLogLevel is the default log verbosity.
	DefaultLogLevel = "info"
	// DefaultLogMaxSizeMB bounds the log file before rotation.
	DefaultLogMaxSizeMB = 10
	// DefaultLogMaxBackups keeps three rotated log files.
	DefaultLogMaxBackups = 3
	// DefaultHistoryRetentionDays keeps three months of task history.
	DefaultHistoryRetentionDays = 90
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
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("platform: replace config: %w", err)
	}
	return nil
}

// Retention returns the retention duration for result bundles.
func (f File) Retention() time.Duration {
	seconds := DefaultRetentionSeconds
	if f.RetentionSeconds != nil {
		seconds = *f.RetentionSeconds
	}
	return time.Duration(seconds) * time.Second
}

// LogMaxSize returns the log rotation size in bytes.
func (f File) LogMaxSize() int64 {
	mb := DefaultLogMaxSizeMB
	if f.LogMaxSizeMB != nil {
		mb = *f.LogMaxSizeMB
	}
	return int64(mb) * 1024 * 1024
}

// LogBackups returns how many rotated log files are kept.
func (f File) LogBackups() int {
	backups := DefaultLogMaxBackups
	if f.LogMaxBackups != nil {
		backups = *f.LogMaxBackups
	}
	return backups
}

// HistoryRetention returns how long history files are kept.
func (f File) HistoryRetention() int {
	days := DefaultHistoryRetentionDays
	if f.HistoryRetentionDays != nil {
		days = *f.HistoryRetentionDays
	}
	return days
}

// DefaultStateDir returns ~/.aurora-dispatch.
func DefaultStateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("platform: user home: %w", err)
	}
	return filepath.Join(home, ".aurora-dispatch"), nil
}

// Validate checks the configuration values. An empty model list is valid:
// the server runs and tells callers to configure a model.
func (f File) Validate() error {
	switch f.Store {
	case "sqlite", "memory":
	default:
		return fmt.Errorf("platform: unknown store %q", f.Store)
	}
	switch f.Runner {
	case "fake", "opencode":
	default:
		return fmt.Errorf("platform: unknown runner %q", f.Runner)
	}
	for provider, a := range f.Accounts {
		if err := a.validate(provider); err != nil {
			return err
		}
	}
	for provider, p := range f.Plans {
		if err := p.validate(provider); err != nil {
			return err
		}
	}
	for provider, c := range f.Credentials {
		if (c.KeysFile != "" || len(c.KeysEnv) > 0) && c.Env == "" {
			return fmt.Errorf("platform: credentials for %q need env, the variable the harness reads the key from", provider)
		}
	}
	return nil
}

// validate checks one account declaration.
func (a AccountFile) validate(provider string) error {
	switch a.Type {
	case "claude", "codex":
	case "command":
		if len(a.Command) == 0 {
			return fmt.Errorf("platform: account %q of type command needs a command", provider)
		}
	default:
		return fmt.Errorf("platform: account %q has unknown type %q (claude, codex or command)", provider, a.Type)
	}
	for _, p := range []float64{a.Limits.SessionPercent, a.Limits.WeeklyPercent} {
		if p < 0 || p > 100 {
			return fmt.Errorf("platform: account %q has a limit outside 0-100", provider)
		}
	}
	return nil
}

// AccountLimitCooldown is how long a provider rests after its account hit
// its usage limit, default 60 minutes.
func (f File) AccountLimitCooldown() time.Duration {
	if f.AccountLimitCooldownMinutes != nil && *f.AccountLimitCooldownMinutes > 0 {
		return time.Duration(*f.AccountLimitCooldownMinutes) * time.Minute
	}
	return time.Hour
}

// LimitCooldown is how long a rate-limited key rests, default 15 minutes.
func (f File) LimitCooldown() time.Duration {
	if f.LimitCooldownMinutes != nil && *f.LimitCooldownMinutes > 0 {
		return time.Duration(*f.LimitCooldownMinutes) * time.Minute
	}
	return 15 * time.Minute
}
