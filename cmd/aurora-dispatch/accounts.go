package main

import (
	"context"

	"github.com/eipastel/aurora-dispatch/internal/adapters/credentials"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/claudecode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/opencode"
	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

// guardObserver feeds the usage a running claude worker reports into the
// guard, which answers with the reason a hard cap was reached.
type guardObserver struct{ guard *usagecap.Guard }

// Observe implements claudecode.UsageObserver.
func (g guardObserver) Observe(provider string, sessionPercent, weeklyPercent float64) string {
	return g.guard.Observe(provider, usagecap.Reading{SessionPercent: sessionPercent, WeeklyPercent: weeklyPercent})
}

// routingRunner sends a task to the claude runner when its model belongs to
// a claude account, and to the default runner otherwise.
type routingRunner struct {
	claude  *claudecode.Runner
	general core.Runner
}

// Run implements core.Runner.
func (r routingRunner) Run(ctx context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	if r.claude.Handles(spec.Model) {
		return r.claude.Run(ctx, spec)
	}
	return r.general.Run(ctx, spec)
}

// poolCredentials adapts the key pool to the opencode runner's port.
type poolCredentials struct{ pool *credentials.Pool }

// Acquire implements opencode.Credentials.
func (p poolCredentials) Acquire(provider string) (opencode.Lease, bool) {
	lease, ok := p.pool.Acquire(provider)
	if !ok {
		return nil, false
	}
	return lease, true
}
