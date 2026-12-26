package core

import "time"

// ModelConfig declares one model the router may choose, as configured by the
// operator. The provider adapters report live status and quota on top of it.
type ModelConfig struct {
	// ID is <provider>/<model>.
	ID string
	// Min is the easiest difficulty routed to this model.
	Min string
	// Max is the hardest difficulty routed to this model.
	Max string
	// MaxConcurrent bounds how many workers may run on this model at
	// once; 0 means unlimited.
	MaxConcurrent int
	// Manual keeps the model out of automatic routing: it runs only the
	// tasks that force it.
	Manual bool
}

// DefaultTimeLimit caps one worker run. It only has to stop a runaway worker:
// one that hangs is stopped much earlier, for printing nothing.
const DefaultTimeLimit = 4 * time.Hour

// Config carries everything the engine needs, injected by the composition
// root. It is plain data: no environment reads happen here.
type Config struct {
	// Models lists the configured models in preference order.
	Models []ModelConfig
	// Retention is how long result bundles are kept.
	Retention time.Duration
	// TimeLimit is how long one worker run may take when the task sets no
	// limit of its own. Zero means DefaultTimeLimit.
	TimeLimit time.Duration
	// PollInterval is how often waiting calls poll the store.
	PollInterval time.Duration
	// LimitCooldown is how long a model that hit its limit is skipped by every
	// task, so parallel tasks do not each rediscover the same exhausted
	// quota. Zero disables it.
	LimitCooldown time.Duration
	// AccountLimitCooldown is how long every model of a provider is skipped
	// after its account (subscription) hit its usage limit. Such limits last
	// hours, so it is longer than LimitCooldown. Zero falls back to
	// LimitCooldown.
	AccountLimitCooldown time.Duration
	// ResumePollInterval is how often a paused task re-checks quota.
	ResumePollInterval time.Duration
	// CheckpointPollInterval is how often a running task's checkpoint is
	// read while the worker runs.
	CheckpointPollInterval time.Duration
	// HeartbeatInterval is how often the engine proves to other server
	// processes that its tasks are alive. Zero means 30 seconds.
	HeartbeatInterval time.Duration
	// TransientRetryDelay is how long a task waits before running again after
	// a provider or connection failure. Zero means 10 seconds.
	TransientRetryDelay time.Duration
}

// DefaultConfig returns the documented defaults. It contains no models:
// models come from the operator's configuration only (aurora-dispatch models
// add), so nothing is hardcoded.
func DefaultConfig() Config {
	return Config{
		Retention:              24 * time.Hour,
		PollInterval:           250 * time.Millisecond,
		ResumePollInterval:     30 * time.Second,
		CheckpointPollInterval: 2 * time.Second,
	}
}
