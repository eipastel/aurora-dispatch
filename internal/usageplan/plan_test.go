package usageplan

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

type fakeLedger struct{ totals core.UsageTotals }

func (f fakeLedger) UsageTotals(context.Context, *time.Time, *time.Time, string) (core.UsageTotals, error) {
	return f.totals, nil
}

func TestCreditPlanReportsShareOfThePlan(t *testing.T) {
	ledger := fakeLedger{core.UsageTotals{ByModel: []task.Usage{
		{Model: "plan/pro", InputTokens: 1_000_000, CacheReadTokens: 10_000_000, OutputTokens: 400_000, ReasoningTokens: 100_000, Steps: 10},
		{Model: "plan/new", InputTokens: 5},
		{Model: "free/x", InputTokens: 1000, CacheReadTokens: 5000},
		{Model: "paid/y", InputTokens: 10, CostUSD: 0.5},
	}}}
	s := New(ledger, nil)
	s.SetPlans([]Plan{{Provider: "plan", Label: "Lite", Kind: "credits", Budget: 1_000_000_000, RenewDay: 20,
		Rates: map[string]Rate{"plan/pro": {Input: 300, CacheRead: 2.5, Output: 600}}}})
	rep, err := s.Build(context.Background(), time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), nil, nil)
	if err != nil || len(rep.Plans) != 1 {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
	p := rep.Plans[0]
	// 1e6*300 + 1e7*2.5 + (4e5+1e5)*600 = 3e8 + 2.5e7 + 3e8 = 6.25e8
	if p.CreditsUsed != 625_000_000 || p.Percent != 62.5 {
		t.Errorf("credits = %v (%.1f%%), want 625M (62.5%%)", p.CreditsUsed, p.Percent)
	}
	if p.PeriodStart != time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) {
		t.Errorf("period start = %v", p.PeriodStart)
	}
	if len(p.Unpriced) != 1 || p.Unpriced[0] != "plan/new" {
		t.Errorf("unpriced = %v", p.Unpriced)
	}
	if len(rep.Others) != 2 {
		t.Fatalf("others = %+v, want the two providers without a plan", rep.Others)
	}
	sum := rep.Summary()
	for _, want := range []string{"62.5% of the plan", "prepaid", "plan/new", "Paid per token: paid/y $0.5000", "free/x"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary missing %q:\n%s", want, sum)
		}
	}
}

func TestPlanCapBlocksTheProviderAtTheCap(t *testing.T) {
	ledger := fakeLedger{core.UsageTotals{ByModel: []task.Usage{{Model: "plan/pro", InputTokens: 1_000_000}}}}
	s := New(ledger, nil)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	plan := Plan{Provider: "plan", Kind: "credits", Budget: 1_000_000_000, RenewDay: 20,
		Rates: map[string]Rate{"plan/pro": {Input: 300}}} // 300M credits = 30%.
	plan.MaxPercent = 50
	s.SetPlans([]Plan{plan})
	if ok, _ := s.Check("plan"); !ok {
		t.Error("30% used under a 50% cap must be allowed")
	}
	plan.MaxPercent = 25
	s.SetPlans([]Plan{plan})
	ok, reason := s.Check("plan")
	if ok || !strings.Contains(reason, "25% cap") {
		t.Errorf("30%% used over a 25%% cap: ok=%v reason=%q", ok, reason)
	}
	if !s.Allowed("other") {
		t.Error("a provider without a plan is always allowed")
	}
}

func TestPeriodStartBeforeRenewDayUsesPreviousMonth(t *testing.T) {
	got := periodStart(time.Date(2027, 1, 5, 3, 0, 0, 0, time.UTC), 20)
	if want := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("start = %v, want %v", got, want)
	}
}

func TestSubscriptionPlanExplainsZeroCost(t *testing.T) {
	ledger := fakeLedger{core.UsageTotals{ByModel: []task.Usage{{Model: "sub/m", InputTokens: 100, Steps: 3}}}}
	s := New(ledger, func(string) (float64, float64, bool) { return 12, 40, true })
	s.SetPlans([]Plan{{Provider: "sub", Kind: "subscription"}})
	rep, _ := s.Build(context.Background(), time.Now(), nil, nil)
	sum := rep.Summary()
	if !strings.Contains(sum, "flat subscription") || !strings.Contains(sum, "12% (session) and 40% (weekly)") {
		t.Errorf("summary:\n%s", sum)
	}
}
