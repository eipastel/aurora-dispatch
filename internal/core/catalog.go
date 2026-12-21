package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// catalog merges configured models with live provider status and running
// counts, producing the picture the router and list_models work with.
type catalog struct {
	cfg      Config
	provider Provider // one aggregated provider source for all models

	mu      sync.Mutex
	running map[string]int
	resting map[string]time.Time // models skipped until the given time.
	slots   map[string]chan struct{}
}

// newCatalog builds the catalog over the configured models.
func newCatalog(cfg Config, providers []Provider) *catalog {
	return &catalog{
		cfg:      cfg,
		provider: aggregate(providers),
		running:  make(map[string]int),
		resting:  make(map[string]time.Time),
		slots:    make(map[string]chan struct{}),
	}
}

// aggregate collapses several providers into one Models call.
type aggregated []Provider

// Models implements Provider by concatenating every provider's models.
func (a aggregated) Models(ctx context.Context) ([]routing.ModelInfo, error) {
	var all []routing.ModelInfo
	for _, p := range a {
		models, err := p.Models(ctx)
		if err != nil {
			return nil, err
		}
		all = append(all, models...)
	}
	return all, nil
}

// aggregate returns one Provider view over many, or nil for none.
func aggregate(providers []Provider) Provider {
	switch len(providers) {
	case 0:
		return nil
	case 1:
		return providers[0]
	default:
		return aggregated(providers)
	}
}

// snapshot returns the current model list: configured models with live
// status when a provider reports it, and running task counts.
func (c *catalog) snapshot(ctx context.Context, now time.Time) ([]routing.ModelInfo, error) {
	live := make(map[string]routing.ModelInfo)
	if c.provider != nil {
		reported, err := c.provider.Models(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: provider status: %v", task.ErrInternal, err)
		}
		for _, m := range reported {
			live[m.ID] = m
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]routing.ModelInfo, 0, len(c.cfg.Models))
	for _, cfgModel := range c.cfg.Models {
		info := routing.ModelInfo{
			ID:              cfgModel.ID,
			Status:          routing.ModelAvailable,
			DifficultyRange: routing.DifficultyRange{Min: cfgModel.Min, Max: cfgModel.Max},
			RunningTasks:    c.running[cfgModel.ID],
		}
		if l, ok := live[cfgModel.ID]; ok {
			info.Status = l.Status
			info.Quota = l.Quota
			info.QuotaUnit = l.QuotaUnit
			info.ResetsAt = l.ResetsAt
		}
		if until, ok := c.resting[cfgModel.ID]; ok && now.Before(until) && info.Status == routing.ModelAvailable {
			info.Status = routing.ModelLimited
			info.ResetsAt = until
		}
		out = append(out, info)
	}
	return out, nil
}

// setModels replaces the configured models, in preference order.
func (c *catalog) setModels(models []ModelConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg.Models = append([]ModelConfig(nil), models...)
}

// rest makes every task skip a model until the given time.
func (c *catalog) rest(id string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resting[id] = until
}

// restProvider makes every task skip all models of a provider until the
// given time.
func (c *catalog) restProvider(provider string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.cfg.Models {
		if p, _ := splitModelID(m.ID); p == provider {
			c.resting[m.ID] = until
		}
	}
}

// wake ends every rest, when the supervisor says quota is back.
func (c *catalog) wake() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.resting)
}

// has reports whether a model id is configured.
func (c *catalog) has(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.cfg.Models {
		if m.ID == id {
			return true
		}
	}
	return false
}

// maxConcurrent returns the configured concurrency bound of a model's
// provider queue, 0 meaning unlimited.
func (c *catalog) maxConcurrent(id string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.cfg.Models {
		if m.ID == id {
			return m.MaxConcurrent
		}
	}
	return 0
}

// acquire enters the provider queue of a model, honoring ctx and the
// configured bound. It returns the release function, which also leaves the
// model's running-task count.
func (c *catalog) acquire(ctx context.Context, id string) (func(), error) {
	c.enter(id)
	release, err := c.acquireSlot(ctx, id)
	if err != nil {
		c.exit(id)
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			release()
			c.exit(id)
		})
	}, nil
}

// acquireSlot takes one slot of the provider queue when bounded.
func (c *catalog) acquireSlot(ctx context.Context, id string) (func(), error) {
	limit := c.maxConcurrent(id)
	if limit <= 0 {
		return func() {}, nil
	}
	c.mu.Lock()
	slot, ok := c.slots[id]
	if !ok {
		slot = make(chan struct{}, limit)
		c.slots[id] = slot
	}
	c.mu.Unlock()
	select {
	case slot <- struct{}{}:
		return func() { <-slot }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// enter counts one running task on a model.
func (c *catalog) enter(id string) {
	c.mu.Lock()
	c.running[id]++
	c.mu.Unlock()
}

// exit removes one running task from a model.
func (c *catalog) exit(id string) {
	c.mu.Lock()
	if c.running[id] > 0 {
		c.running[id]--
	}
	c.mu.Unlock()
}
