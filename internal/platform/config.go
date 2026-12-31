// Package platform loads configuration and sets up logging. Configuration
// is parsed here once and injected into the core; nothing deeper reads the
// environment or files.
package platform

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
	// AutoUpdate installs new releases while the server runs, default true.
	AutoUpdate *bool `json:"auto_update,omitempty"`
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
	// MaxConcurrent bounds the queue of the model; 0 means unlimited.
	MaxConcurrent int `json:"max_concurrent,omitempty"`
	// Manual keeps the model out of automatic routing: it runs only the
	// tasks that force it.
	Manual bool `json:"manual,omitempty"`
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
	// MaxSteps caps the agent steps of one worker run, default 150.
	MaxSteps int `json:"max_steps,omitempty"`
	// TaskTimeoutSeconds caps the wall-clock time of one worker run, default
	// 14400. It applies to the workers of claude accounts too, and a task may
	// set its own limit.
	TaskTimeoutSeconds int `json:"task_timeout_seconds,omitempty"`
	// StallTimeoutSeconds stops a worker run that prints nothing for that
	// long, default 1200; 0 disables it. It applies to the workers of claude
	// accounts too. A harness reports a command only when it ends, so a long
	// build is silent.
	StallTimeoutSeconds *int `json:"stall_timeout_seconds,omitempty"`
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
	// Status is completed, limit_hit, timed_out or failed. Default completed.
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
