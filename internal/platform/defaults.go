package platform

import "time"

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
	// DefaultStallTimeoutSeconds is deliberately long, so that a slow build
	// is not mistaken for a hung worker.
	DefaultStallTimeoutSeconds = 1200
)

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

// AutoUpdates reports whether new releases are installed automatically.
func (f File) AutoUpdates() bool { return f.AutoUpdate == nil || *f.AutoUpdate }

// StallTimeout returns how long a worker may print nothing, zero for ever.
func (f File) StallTimeout() time.Duration {
	seconds := DefaultStallTimeoutSeconds
	if f.OpenCode.StallTimeoutSeconds != nil {
		seconds = *f.OpenCode.StallTimeoutSeconds
	}
	return time.Duration(seconds) * time.Second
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
