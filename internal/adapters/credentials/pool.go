// Package credentials rotates several API keys of one provider across
// worker runs and remembers which keys are rate limited, so free quotas are
// spent first and a limited key is skipped until its cooldown ends. Secrets
// live only in memory: they are never logged, persisted or returned by any
// method except Lease.Env, which feeds the worker process environment.
package credentials

import (
	"fmt"
	"sync"
	"time"
)

// DefaultCooldown is how long a rate-limited key rests before it is used
// again, since providers rarely report when a quota resets.
const DefaultCooldown = 15 * time.Minute

// Pool tracks the keys of every provider.
type Pool struct {
	mu        sync.Mutex
	now       func() time.Time
	cooldown  time.Duration
	providers map[string]*providerKeys
}

// providerKeys holds the keys of one provider. A provider without configured
// keys has a single ambient key: the harness uses its own stored login, and
// the pool only remembers whether that login is rate limited.
type providerKeys struct {
	envName string
	keys    []*key
}

// key is one credential and its rate-limit state.
type key struct {
	secret   string
	until    time.Time
	lastUsed time.Time
}

// New returns a pool. A non-positive cooldown means DefaultCooldown and a
// nil clock means time.Now.
func New(cooldown time.Duration, now func() time.Time) *Pool {
	if cooldown <= 0 {
		cooldown = DefaultCooldown
	}
	if now == nil {
		now = time.Now
	}
	return &Pool{now: now, cooldown: cooldown, providers: make(map[string]*providerKeys)}
}

// Add registers the keys of a provider. envName is the environment variable
// the harness reads the provider key from.
func (p *Pool) Add(provider, envName string, secrets []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pk := &providerKeys{envName: envName}
	for _, s := range secrets {
		pk.keys = append(pk.keys, &key{secret: s})
	}
	p.providers[provider] = pk
}

// Remove forgets the keys of a provider; it falls back to the harness login.
func (p *Pool) Remove(provider string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.providers, provider)
}

// Stats reports how many keys a provider has and how many are resting. A
// provider without configured keys reports zero keys.
func (p *Pool) Stats(provider string) (keys, resting int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pk, ok := p.providers[provider]
	if !ok || (len(pk.keys) == 1 && pk.keys[0].secret == "") {
		return 0, 0
	}
	now := p.now()
	for _, k := range pk.keys {
		if now.Before(k.until) {
			resting++
		}
	}
	return len(pk.keys), resting
}

// Lease is one key handed to one worker run.
type Lease struct {
	pool     *Pool
	provider string
	k        *key
	envName  string
	index    int
	total    int
}

// Acquire hands out the usable key that rested longest, so concurrent runs
// spread over the keys. It reports false when every key is limited.
func (p *Pool) Acquire(provider string) (*Lease, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pk := p.entry(provider)
	now := p.now()
	var best *key
	bestIndex := 0
	for i, k := range pk.keys {
		if now.Before(k.until) {
			continue
		}
		if best == nil || k.lastUsed.Before(best.lastUsed) {
			best, bestIndex = k, i
		}
	}
	if best == nil {
		return nil, false
	}
	best.lastUsed = now
	return &Lease{pool: p, provider: provider, k: best, envName: pk.envName, index: bestIndex + 1, total: len(pk.keys)}, true
}

// Available reports whether the provider has at least one usable key.
func (p *Pool) Available(provider string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.usable(p.entry(provider))
}

// entry returns the provider's keys, creating the ambient entry on first use.
// The caller holds the mutex.
func (p *Pool) entry(provider string) *providerKeys {
	pk, ok := p.providers[provider]
	if !ok {
		pk = &providerKeys{keys: []*key{{}}}
		p.providers[provider] = pk
	}
	return pk
}

// usable reports whether any key is outside its cooldown. The caller holds
// the mutex.
func (p *Pool) usable(pk *providerKeys) bool {
	now := p.now()
	for _, k := range pk.keys {
		if !now.Before(k.until) {
			return true
		}
	}
	return false
}

// Env returns the environment entries the worker process needs for this
// key. It is empty for an ambient key, which uses the harness login.
func (l *Lease) Env() []string {
	if l.k.secret == "" || l.envName == "" {
		return nil
	}
	return []string{l.envName + "=" + l.k.secret}
}

// Label names the key for logs without revealing it, for example "2/7".
func (l *Lease) Label() string {
	return fmt.Sprintf("%s key %d/%d", l.provider, l.index, l.total)
}

// ReportLimit rests the key for the cooldown and reports whether another key
// of the provider is still usable.
func (l *Lease) ReportLimit() bool {
	l.pool.mu.Lock()
	defer l.pool.mu.Unlock()
	l.k.until = l.pool.now().Add(l.pool.cooldown)
	return l.pool.usable(l.pool.entry(l.provider))
}
