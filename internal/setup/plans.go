package setup

import (
	"fmt"
	"sort"

	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

// applyPlans hands the configured plans to the usage report.
func (s *Service) applyPlans(cfg platform.File) {
	if s.deps.Plans == nil {
		return
	}
	plans := make([]usageplan.Plan, 0, len(cfg.Plans))
	for provider, p := range cfg.Plans {
		rates := make(map[string]usageplan.Rate, len(p.Rates))
		for model, r := range p.Rates {
			rates[model] = usageplan.Rate{Input: r.Input, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite, Output: r.Output}
		}
		plans = append(plans, usageplan.Plan{
			Provider: provider, Label: p.Label, Kind: p.Kind,
			Budget: p.CreditsBudget, RenewDay: p.RenewDay, Rates: rates, MaxPercent: p.MaxPercent,
		})
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].Provider < plans[j].Provider })
	s.deps.Plans.SetPlans(plans)
}

// PlanInput describes how a provider is billed.
type PlanInput struct {
	// Provider is the provider part of the model ids.
	Provider string
	// Label is a human name of the plan.
	Label string
	// Kind is "credits" or "subscription".
	Kind string
	// CreditsBudget is the credits per period of a credits plan.
	CreditsBudget int64
	// RenewDay is the day of the month the period restarts.
	RenewDay int
	// Rates maps a full model id to its credit price per token.
	Rates map[string]platform.RateFile
	// MaxPercent is the hard cap on the share of the budget; 0 means none.
	MaxPercent float64
}

// SetPlan declares or updates how a provider is billed, so usage reports can
// state how much of the plan a session consumed.
func (s *Service) SetPlan(in PlanInput) error {
	if in.Provider == "" {
		return fmt.Errorf("%w: provider is required", errInvalid)
	}
	_, err := s.change(func(cfg *platform.File) error {
		if cfg.Plans == nil {
			cfg.Plans = map[string]platform.PlanFile{}
		}
		cfg.Plans[in.Provider] = platform.PlanFile{
			Label: in.Label, Kind: in.Kind, CreditsBudget: in.CreditsBudget, RenewDay: in.RenewDay, Rates: in.Rates, MaxPercent: in.MaxPercent,
		}
		return nil
	})
	return err
}

// RemovePlan forgets a provider's billing plan.
func (s *Service) RemovePlan(provider string) error {
	_, err := s.change(func(cfg *platform.File) error {
		if _, ok := cfg.Plans[provider]; !ok {
			return fmt.Errorf("%w: plan %q is not configured", errInvalid, provider)
		}
		delete(cfg.Plans, provider)
		return nil
	})
	return err
}
