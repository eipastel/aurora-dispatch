package usageplan

import (
	"fmt"
	"strings"
)

// Summary renders the report as plain sentences an agent can relay to the
// user as they are.
func (r Report) Summary() string {
	var b strings.Builder
	for _, p := range r.Plans {
		b.WriteString(p.sentence())
		b.WriteString("\n")
	}
	if len(r.Others) > 0 {
		b.WriteString(othersSentence(r.Others))
		b.WriteString("\n")
	}
	if len(r.Plans) == 0 && len(r.Others) == 0 {
		b.WriteString("No usage recorded yet.\n")
	}
	b.WriteString("Aurora counts only the tasks it ran, and a task's tokens are recorded when it ends. The provider's own console is the source of truth.")
	return b.String()
}

// sentence explains one plan.
func (p PlanReport) sentence() string {
	name := p.Provider
	if p.Label != "" {
		name += " (" + p.Label + ")"
	}
	if p.Kind != "credits" {
		s := fmt.Sprintf("%s is a flat subscription: no per-token price, so cost is 0 dollars by design; %s tokens in %d steps since %s.",
			name, human(float64(p.Tokens)), p.Steps, p.PeriodStart.Format("2006-01-02"))
		if p.WindowsKnown {
			s += fmt.Sprintf(" Its windows are at %.0f%% (session) and %.0f%% (weekly).", p.SessionPercent, p.WeeklyPercent)
		} else {
			s += " Aurora cannot read how much of its windows is used."
		}
		return s
	}
	s := fmt.Sprintf("%s: about %s of %s credits (%.1f%% of the plan) since %s, estimated from tokens. Dollars show 0 because the plan is prepaid; credits are what runs out.",
		name, human(p.CreditsUsed), human(float64(p.Budget)), p.Percent, p.PeriodStart.Format("2006-01-02"))
	if len(p.Models) > 0 {
		parts := make([]string, 0, len(p.Models))
		for _, m := range p.Models {
			parts = append(parts, fmt.Sprintf("%s %s", m.Model, human(m.Credits)))
		}
		s += " By model: " + strings.Join(parts, ", ") + "."
	}
	if len(p.Unpriced) > 0 {
		s += " Not counted, no rate configured: " + strings.Join(p.Unpriced, ", ") + "."
	}
	return s + " Anything else using the same key, and the off-peak discount, are not reflected."
}

// othersSentence explains the providers without a plan.
func othersSentence(others []OtherUsage) string {
	var priced, unpriced []string
	for _, o := range others {
		if o.CostUSD > 0 {
			priced = append(priced, fmt.Sprintf("%s $%.4f", o.Model, o.CostUSD))
		} else {
			unpriced = append(unpriced, fmt.Sprintf("%s (%s tokens)", o.Model, human(float64(o.Tokens))))
		}
	}
	var parts []string
	if len(priced) > 0 {
		parts = append(parts, "Paid per token: "+strings.Join(priced, ", ")+".")
	}
	if len(unpriced) > 0 {
		parts = append(parts, "No per-token price recorded (free tier or a flat plan Aurora has no plan entry for): "+strings.Join(unpriced, ", ")+".")
	}
	return strings.Join(parts, " ")
}

// human formats a large number with a unit.
func human(v float64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.2f billion", v/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.1f million", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.0f thousand", v/1e3)
	}
	return fmt.Sprintf("%.0f", v)
}
