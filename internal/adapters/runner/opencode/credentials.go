package opencode

import (
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// Lease is one provider key handed to one worker run.
type Lease interface {
	// Env returns the environment entries that give the worker the key.
	// It is empty when the harness uses its own stored login.
	Env() []string
	// Label names the key for logs without revealing it.
	Label() string
	// ReportLimit rests the key and reports whether another key of the
	// provider is still usable.
	ReportLimit() bool
}

// Credentials hands out provider keys, spreading runs over several keys of
// the same provider and skipping the ones that are rate limited. It is
// defined here, where it is consumed, and implemented by an adapter.
type Credentials interface {
	// Acquire returns a usable key, or false when every key of the provider
	// is limited.
	Acquire(provider string) (Lease, bool)
}

// providerOf returns the provider part of a <provider>/<model> id.
func providerOf(model string) string {
	provider, _, _ := strings.Cut(model, "/")
	return provider
}

// allKeysLimited is the outcome of a run that could not start because every
// key of the provider is resting.
func allKeysLimited(provider string) core.Outcome {
	return core.Outcome{
		Status:    core.OutcomeLimitHit,
		LimitSeen: true,
		Detail:    "every key of provider " + provider + " is rate limited; waiting for a quota reset",
	}
}

// markKeyLimit rests the leased key when the run hit a limit and tells the
// engine whether another key can continue on the same model.
func (r *Runner) markKeyLimit(lease Lease, outcome *core.Outcome) {
	if lease == nil || outcome.Status != core.OutcomeLimitHit {
		return
	}
	outcome.RetrySameModel = lease.ReportLimit()
	r.logger.Info("provider key rate limited", "key", lease.Label(), "other_key_available", outcome.RetrySameModel)
}
