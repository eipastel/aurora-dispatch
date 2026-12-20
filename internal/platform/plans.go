package platform

import "fmt"

// Plan kinds.
const (
	// PlanCredits is a plan with a monthly budget of credits that models
	// consume at their own rates per token.
	PlanCredits = "credits"
	// PlanSubscription is a flat subscription without a per-token price. Its
	// limits are percentages of a window (see accounts).
	PlanSubscription = "subscription"
)

// PlanFile describes how one provider is billed.
type PlanFile struct {
	// Label is a human name, for example the plan tier.
	Label string `json:"label,omitempty"`
	// Kind is "credits" or "subscription".
	Kind string `json:"kind"`
	// CreditsBudget is the credits the plan includes per period (credits).
	CreditsBudget int64 `json:"credits_budget,omitempty"`
	// RenewDay is the day of the month the plan period restarts, 1 to 28,
	// default 1.
	RenewDay int `json:"renew_day,omitempty"`
	// Rates maps a full model id to its credit price per token (credits).
	Rates map[string]RateFile `json:"rates,omitempty"`
	// MaxPercent is a hard cap: once the estimated share of the budget used
	// in the period reaches it, the provider's models are not used. 0 means
	// no cap. The estimate only counts what Aurora ran, so leave headroom.
	MaxPercent float64 `json:"max_percent,omitempty"`
}

// RateFile is the credit price of one model, per token.
type RateFile struct {
	// Input prices prompt tokens that were not in the cache.
	Input float64 `json:"input"`
	// CacheRead prices prompt tokens served from the cache.
	CacheRead float64 `json:"cache_read"`
	// CacheWrite prices tokens written to the cache, usually 0.
	CacheWrite float64 `json:"cache_write,omitempty"`
	// Output prices generated tokens; reasoning tokens count as output.
	Output float64 `json:"output"`
}

// validate checks one plan declaration.
func (p PlanFile) validate(provider string) error {
	switch p.Kind {
	case PlanSubscription:
	case PlanCredits:
		if p.CreditsBudget <= 0 {
			return fmt.Errorf("platform: plan %q needs a positive credits_budget", provider)
		}
		if len(p.Rates) == 0 {
			return fmt.Errorf("platform: plan %q needs rates per model", provider)
		}
	default:
		return fmt.Errorf("platform: plan %q has unknown kind %q (credits or subscription)", provider, p.Kind)
	}
	if p.MaxPercent < 0 || p.MaxPercent > 100 {
		return fmt.Errorf("platform: plan %q max_percent must be between 0 and 100", provider)
	}
	if p.RenewDay < 0 || p.RenewDay > 28 {
		return fmt.Errorf("platform: plan %q renew_day must be between 1 and 28", provider)
	}
	for model, r := range p.Rates {
		if r.Input < 0 || r.CacheRead < 0 || r.CacheWrite < 0 || r.Output < 0 {
			return fmt.Errorf("platform: plan %q has a negative rate for %q", provider, model)
		}
	}
	return nil
}
