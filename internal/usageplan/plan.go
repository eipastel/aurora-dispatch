// Package usageplan explains usage in the terms each provider bills it: a
// share of a credit plan, the window caps of a subscription, or money. The
// ledger only knows tokens, so without this an agent can report "0 dollars"
// for work that used a third of a monthly plan.
package usageplan

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Plan is how one provider is billed.
type Plan struct {
	// Provider is the provider part of the model ids.
	Provider string
	// Label is a human name of the plan.
	Label string
	// Kind is "credits" or "subscription".
	Kind string
	// Budget is the credits per period of a credits plan.
	Budget int64
	// RenewDay is the day of the month the period restarts, 1 to 28.
	RenewDay int
	// Rates maps a full model id to its credit price per token.
	Rates map[string]Rate
	// MaxPercent is the hard cap on the estimated share of the budget; 0
	// means none.
	MaxPercent float64
}

// Rate is the credit price of one model per token.
type Rate struct {
	Input, CacheRead, CacheWrite, Output float64
}

// Ledger is the usage ledger the report reads.
type Ledger interface {
	// UsageTotals aggregates the ledger; nil bounds mean unbounded.
	UsageTotals(ctx context.Context, from, to *time.Time, model string) (core.UsageTotals, error)
}

// Windows reads the usage windows of a capped subscription account. It
// reports ok=false when no reading exists.
type Windows func(provider string) (session, weekly float64, ok bool)

// Service builds usage reports.
type Service struct {
	ledger  Ledger
	windows Windows

	mu    sync.RWMutex
	plans map[string]Plan
	// checks caches the cap evaluation per provider.
	checks map[string]capCheck
	now    func() time.Time
}

// New returns a service. windows may be nil.
func New(ledger Ledger, windows Windows) *Service {
	return &Service{ledger: ledger, windows: windows, plans: map[string]Plan{}, checks: map[string]capCheck{}, now: time.Now}
}

// Bind connects the ledger and the account windows once the engine exists;
// the service is created earlier so the router can already ask for caps.
func (s *Service) Bind(ledger Ledger, windows Windows) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ledger, s.windows = ledger, windows
}

// SetPlans replaces the known plans, for configuration changes while the
// server runs.
func (s *Service) SetPlans(plans []Plan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans = make(map[string]Plan, len(plans))
	s.checks = map[string]capCheck{}
	for _, p := range plans {
		s.plans[p.Provider] = p
	}
}

// ModelCredits is the estimated credits one model consumed.
type ModelCredits struct {
	Model   string
	Credits float64
	// Tokens is the total tokens the ledger counted for the model.
	Tokens int64
}

// PlanReport is the consumption of one plan in its current period.
type PlanReport struct {
	Provider, Label, Kind string
	// PeriodStart is when the current period began.
	PeriodStart time.Time
	// CreditsUsed is the estimate; Budget the plan's credits; Percent the
	// estimated share used.
	CreditsUsed float64
	Budget      int64
	Percent     float64
	// Models lists what each model consumed, largest first.
	Models []ModelCredits
	// Unpriced lists models used without a rate, so not counted.
	Unpriced []string
	// Tokens and Steps total the ledger for the provider in the period.
	Tokens int64
	Steps  int
	// SessionPercent and WeeklyPercent are the account windows of a
	// subscription, valid when WindowsKnown.
	SessionPercent, WeeklyPercent float64
	WindowsKnown                  bool
}

// OtherUsage is usage of a provider without a plan.
type OtherUsage struct {
	Model   string
	Tokens  int64
	Steps   int
	CostUSD float64
}

// Report is the full explanation.
type Report struct {
	Plans  []PlanReport
	Others []OtherUsage
}

// Build reads the ledger and explains it. Plan windows are the plans'
// current periods; usage of providers without a plan honors from and to.
func (s *Service) Build(ctx context.Context, now time.Time, from, to *time.Time) (Report, error) {
	s.mu.RLock()
	ledger, windowsFn := s.ledger, s.windows
	plans := make([]Plan, 0, len(s.plans))
	for _, p := range s.plans {
		plans = append(plans, p)
	}
	s.mu.RUnlock()
	sort.Slice(plans, func(i, j int) bool { return plans[i].Provider < plans[j].Provider })

	var rep Report
	if ledger == nil {
		return rep, nil
	}
	for _, p := range plans {
		start := periodStart(now, p.RenewDay)
		totals, err := ledger.UsageTotals(ctx, &start, nil, "")
		if err != nil {
			return Report{}, err
		}
		rep.Plans = append(rep.Plans, planReport(p, start, totals, windowsFn))
	}
	totals, err := ledger.UsageTotals(ctx, from, to, "")
	if err != nil {
		return Report{}, err
	}
	for _, u := range totals.ByModel {
		if _, planned := s.planOf(u.Model); planned {
			continue
		}
		rep.Others = append(rep.Others, OtherUsage{Model: u.Model, Tokens: tokens(u), Steps: u.Steps, CostUSD: u.CostUSD})
	}
	return rep, nil
}

// planOf returns the plan serving a model id's provider.
func (s *Service) planOf(model string) (Plan, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for provider, p := range s.plans {
		if len(model) > len(provider) && model[:len(provider)] == provider && model[len(provider)] == '/' {
			return p, true
		}
	}
	return Plan{}, false
}

// planReport computes one plan's consumption from the ledger totals.
func planReport(p Plan, start time.Time, totals core.UsageTotals, windows Windows) PlanReport {
	r := PlanReport{Provider: p.Provider, Label: p.Label, Kind: p.Kind, PeriodStart: start, Budget: p.Budget}
	for _, u := range totals.ByModel {
		if provider(u.Model) != p.Provider {
			continue
		}
		r.Tokens += tokens(u)
		r.Steps += u.Steps
		if p.Kind != "credits" {
			continue
		}
		rate, ok := p.Rates[u.Model]
		if !ok {
			r.Unpriced = append(r.Unpriced, u.Model)
			continue
		}
		credits := float64(u.InputTokens)*rate.Input + float64(u.CacheReadTokens)*rate.CacheRead +
			float64(u.CacheWriteTokens)*rate.CacheWrite + float64(u.OutputTokens+u.ReasoningTokens)*rate.Output
		r.CreditsUsed += credits
		r.Models = append(r.Models, ModelCredits{Model: u.Model, Credits: credits, Tokens: tokens(u)})
	}
	sort.Slice(r.Models, func(i, j int) bool { return r.Models[i].Credits > r.Models[j].Credits })
	if p.Budget > 0 {
		r.Percent = r.CreditsUsed / float64(p.Budget) * 100
	}
	if windows != nil {
		r.SessionPercent, r.WeeklyPercent, r.WindowsKnown = windows(p.Provider)
	}
	return r
}

// periodStart returns the most recent renewal day at 00:00 UTC.
func periodStart(now time.Time, renewDay int) time.Time {
	if renewDay < 1 {
		renewDay = 1
	}
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), renewDay, 0, 0, 0, 0, time.UTC)
	if start.After(now) {
		start = start.AddDate(0, -1, 0)
	}
	return start
}

// provider returns the provider part of a model id.
func provider(model string) string {
	for i := 0; i < len(model); i++ {
		if model[i] == '/' {
			return model[:i]
		}
	}
	return model
}

// tokens totals every token kind of one usage entry.
func tokens(u task.Usage) int64 {
	return u.InputTokens + u.OutputTokens + u.ReasoningTokens + u.CacheReadTokens + u.CacheWriteTokens
}
