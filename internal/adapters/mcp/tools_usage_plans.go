package mcp

import (
	"context"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

// UsageExplainer explains the ledger in each provider's billing terms. It is
// defined here, where it is consumed.
type UsageExplainer interface {
	// Build reads the ledger; plan windows are the plans' current periods.
	Build(ctx context.Context, now time.Time, from, to *time.Time) (usageplan.Report, error)
}

// WithVersion sets the server version reported to MCP clients.
func WithVersion(v string) Option {
	return func(s *Server) { s.version = v }
}

// WithUsageExplainer enables plan-aware usage reports.
func WithUsageExplainer(u UsageExplainer) Option {
	return func(s *Server) { s.usage = u }
}

// planUsageOut is one plan of the get_usage output.
type planUsageOut struct {
	Provider       string          `json:"provider"`
	Label          string          `json:"label,omitempty"`
	Kind           string          `json:"kind"`
	PeriodStart    string          `json:"period_start"`
	CreditsUsed    float64         `json:"credits_used_estimate,omitempty"`
	CreditsBudget  int64           `json:"credits_budget,omitempty"`
	PercentUsed    float64         `json:"percent_used_estimate,omitempty"`
	Tokens         int64           `json:"tokens"`
	Steps          int             `json:"steps"`
	SessionPercent float64         `json:"session_percent,omitempty"`
	WeeklyPercent  float64         `json:"weekly_percent,omitempty"`
	Models         []modelCredsOut `json:"models,omitempty"`
	Unpriced       []string        `json:"models_without_rate,omitempty"`
}

// modelCredsOut is the credits one model consumed.
type modelCredsOut struct {
	Model   string  `json:"model"`
	Credits float64 `json:"credits_estimate"`
	Tokens  int64   `json:"tokens"`
}

// explainUsage fills the plan-aware part of the usage output. It is best
// effort: the ledger totals are returned even when the explanation fails.
func (s *Server) explainUsage(ctx context.Context, from, to *time.Time, out *usageTotalsOut) {
	if s.usage == nil {
		return
	}
	rep, err := s.usage.Build(ctx, time.Now(), from, to)
	if err != nil {
		s.logger.Error("explain usage failed", "error", err)
		return
	}
	out.Summary = rep.Summary()
	for _, p := range rep.Plans {
		po := planUsageOut{
			Provider: p.Provider, Label: p.Label, Kind: p.Kind, PeriodStart: p.PeriodStart.Format(rfc3339),
			CreditsUsed: p.CreditsUsed, CreditsBudget: p.Budget, PercentUsed: p.Percent,
			Tokens: p.Tokens, Steps: p.Steps, Unpriced: p.Unpriced,
		}
		if p.WindowsKnown {
			po.SessionPercent, po.WeeklyPercent = p.SessionPercent, p.WeeklyPercent
		}
		for _, m := range p.Models {
			po.Models = append(po.Models, modelCredsOut{Model: m.Model, Credits: m.Credits, Tokens: m.Tokens})
		}
		out.Plans = append(out.Plans, po)
	}
}
