// Package usagecap enforces hard usage limits on provider accounts. A cap is
// a percentage of the account's session window or weekly window; once the
// account's real usage reaches it, the provider's models stop being used,
// whoever consumed that usage. Usage comes from a Source, which reads the
// percentage from the account itself.
package usagecap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Caps are the hard limits of one account, as percentages of the window.
// Zero disables that cap.
type Caps struct {
	// SessionPercent caps the short window (about five hours).
	SessionPercent float64
	// WeeklyPercent caps the weekly window.
	WeeklyPercent float64
}

// Reading is the account usage at one moment, in percent.
type Reading struct {
	// SessionPercent is the usage of the short window.
	SessionPercent float64
	// WeeklyPercent is the usage of the weekly window.
	WeeklyPercent float64
}

// Source reads the current usage of one account.
type Source interface {
	// Read returns the usage, or an error when it cannot be determined.
	Read(ctx context.Context) (Reading, error)
}

// Exceeds reports which cap the reading reached, or "".
func (c Caps) Exceeds(r Reading) string {
	if c.SessionPercent > 0 && r.SessionPercent >= c.SessionPercent {
		return fmt.Sprintf("session usage %.0f%% reached the %.0f%% cap", r.SessionPercent, c.SessionPercent)
	}
	if c.WeeklyPercent > 0 && r.WeeklyPercent >= c.WeeklyPercent {
		return fmt.Sprintf("weekly usage %.0f%% reached the %.0f%% cap", r.WeeklyPercent, c.WeeklyPercent)
	}
	return ""
}

// Retry and cache timings of the guard.
const (
	// DefaultTTL is how long a reading is trusted before it is read again.
	DefaultTTL = 10 * time.Minute
	// failureBackoff is how long a failed read is not retried.
	failureBackoff = time.Minute
	// readTimeout bounds one read of a source.
	readTimeout = 90 * time.Second
)

// Guard keeps one cap and one usage source per provider.
type Guard struct {
	mu      sync.Mutex
	now     func() time.Time
	ttl     time.Duration
	logger  *slog.Logger
	entries map[string]*entry
	// ctx ends the background reads; cancel and closed belong to Close.
	ctx    context.Context
	cancel context.CancelFunc
	closed bool
	wg     sync.WaitGroup
}

// entry is the state of one guarded provider.
type entry struct {
	caps    Caps
	source  Source
	reading Reading
	known   bool
	at      time.Time
	failed  bool
	reason  string
	// pending marks a background read that has not ended, reading one in
	// progress by anyone.
	pending, inflight bool
	// turn holds one token: only its owner may read the source.
	turn chan struct{}
}

// New returns a guard. A non-positive ttl means DefaultTTL; nil clock and
// logger mean time.Now and a discarding logger.
func New(ttl time.Duration, now func() time.Time, logger *slog.Logger) *Guard {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Guard{now: now, ttl: ttl, logger: logger, entries: make(map[string]*entry), ctx: ctx, cancel: cancel}
}

// Add guards a provider with caps read from source.
func (g *Guard) Add(provider string, caps Caps, source Source) {
	g.mu.Lock()
	defer g.mu.Unlock()
	// The turn survives a change of caps, so a provider is never read twice
	// at once.
	turn := make(chan struct{}, 1)
	if old, ok := g.entries[provider]; ok {
		turn = old.turn
	}
	g.entries[provider] = &entry{caps: caps, source: source, turn: turn}
}

// Remove stops guarding a provider.
func (g *Guard) Remove(provider string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, provider)
}

// State returns the last reading of a guarded provider, whether one is
// known, and the reason the provider is blocked ("" when it is allowed).
// It never reads the source.
func (g *Guard) State(provider string) (Reading, bool, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.entries[provider]
	if !ok {
		return Reading{}, false, ""
	}
	return e.reading, e.known, e.reason
}

// Allowed reports whether the provider's models may be used now. Providers
// without a cap are always allowed. When the usage cannot be read the answer
// is no: a cap that cannot be checked must not be risked.
func (g *Guard) Allowed(provider string) bool {
	g.mu.Lock()
	e, ok := g.entries[provider]
	g.mu.Unlock()
	if !ok {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	if err := g.refresh(ctx, provider, e); err != nil {
		g.logger.Warn("usage read still running; provider not used", "provider", provider, "error", err)
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return e.reason == ""
}

// Observe feeds a reading taken from a running worker, so a cap is enforced
// without waiting for the next poll. It returns the reason when the reading
// reached a cap.
func (g *Guard) Observe(provider string, r Reading) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.entries[provider]
	if !ok {
		return ""
	}
	e.reading, e.known, e.at, e.failed = r, true, g.now(), false
	e.reason = e.caps.Exceeds(r)
	return e.reason
}

// Reason explains why the provider is blocked, or "" when it is allowed.
func (g *Guard) Reason(provider string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := g.entries[provider]; ok {
		return e.reason
	}
	return ""
}

// refresh reads the source when the cached reading is stale. Reads of one
// provider are serialized so concurrent callers share one probe; it returns
// the context error when ctx ends while waiting for another caller's read.
func (g *Guard) refresh(ctx context.Context, provider string, e *entry) error {
	if g.fresh(e) {
		return nil
	}
	select {
	case e.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-e.turn }()
	// The previous owner of the turn may have just read.
	if !g.fresh(e) {
		g.read(ctx, provider, e)
	}
	return nil
}

// fresh reports whether the cached reading can still be trusted.
func (g *Guard) fresh(e *entry) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.freshLocked(e)
}

// freshLocked is fresh for a caller that holds mu.
func (g *Guard) freshLocked(e *entry) bool {
	wait := g.ttl
	if e.failed {
		wait = failureBackoff
	}
	return (e.known || e.failed) && g.now().Sub(e.at) < wait
}

// read reads the source once and records the result.
func (g *Guard) read(ctx context.Context, provider string, e *entry) {
	g.mu.Lock()
	e.inflight = true
	g.mu.Unlock()
	reading, err := e.source.Read(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	e.inflight = false
	// A read stopped by Close says nothing about the account.
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	e.at = g.now()
	if err != nil {
		e.failed, e.reason = true, "usage cannot be read: "+err.Error()
		g.logger.Warn("usage read failed; provider blocked", "provider", provider, "error", err)
		return
	}
	e.reading, e.known, e.failed = reading, true, false
	e.reason = e.caps.Exceeds(reading)
	if e.reason != "" {
		g.logger.Info("provider blocked by usage cap", "provider", provider, "reason", e.reason)
	}
}
