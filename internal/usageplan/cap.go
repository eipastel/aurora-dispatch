package usageplan

import (
	"context"
	"fmt"
	"time"
)

// capCacheTTL is how long a cap evaluation is reused: the router asks on every
// decision, and the ledger moves slowly.
const capCacheTTL = 30 * time.Second

// capCheck is one cached cap evaluation.
type capCheck struct {
	at      time.Time
	blocked bool
	reason  string
}

// Allowed reports whether a provider may be used under its plan's hard cap.
// Providers without a plan or without a cap are always allowed. When the
// ledger cannot be read the provider stays allowed: the estimate only counts
// what Aurora ran, so it is a guard rail, not an account balance.
func (s *Service) Allowed(provider string) bool {
	ok, _ := s.Check(provider)
	return ok
}

// Check is Allowed with the reason a provider is blocked.
func (s *Service) Check(provider string) (bool, string) {
	s.mu.RLock()
	plan, has := s.plans[provider]
	ledger := s.ledger
	cached, fresh := s.checks[provider], false
	if c, ok := s.checks[provider]; ok && s.now().Sub(c.at) < capCacheTTL {
		fresh = true
	}
	s.mu.RUnlock()
	if !has || ledger == nil || plan.Kind != "credits" || plan.MaxPercent <= 0 {
		return true, ""
	}
	if fresh {
		return !cached.blocked, cached.reason
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := periodStart(s.now(), plan.RenewDay)
	totals, err := ledger.UsageTotals(ctx, &start, nil, "")
	if err != nil {
		return true, ""
	}
	rep := planReport(plan, start, totals, nil)
	check := capCheck{at: s.now()}
	if rep.Percent >= plan.MaxPercent {
		check.blocked = true
		check.reason = fmt.Sprintf("estimated %.0f%% of the %s plan used, at its %.0f%% cap", rep.Percent, provider, plan.MaxPercent)
	}
	s.mu.Lock()
	s.checks[provider] = check
	s.mu.Unlock()
	return !check.blocked, check.reason
}
