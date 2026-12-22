package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// trackRecordWindow is how far back the router looks at how models did, so a
// model that failed gets new chances after a while.
const trackRecordWindow = 7 * 24 * time.Hour

// catalog merges configured models with live provider status and what every
// server process shares about them, producing the picture the router and
// list_models work with.
type catalog struct {
	cfg      Config
	provider Provider // one aggregated provider source for all models
	shared   SharedState

	mu sync.Mutex // guards cfg.Models
}

// newCatalog builds the catalog over the configured models.
func newCatalog(cfg Config, providers []Provider, shared SharedState) *catalog {
	return &catalog{cfg: cfg, provider: aggregate(providers), shared: shared}
}

// aggregate collapses several providers into one Models call.
type aggregated []Provider

// Models implements Provider by concatenating every provider's models.
func (a aggregated) Models(ctx context.Context) ([]routing.ModelInfo, error) {
	return a.concat(ctx, Provider.Models)
}

// LastKnownModels implements Provider the same way, without waiting.
func (a aggregated) LastKnownModels(ctx context.Context) ([]routing.ModelInfo, error) {
	return a.concat(ctx, Provider.LastKnownModels)
}

// modelsQuery is one of the two ways to ask a provider for its models.
type modelsQuery func(Provider, context.Context) ([]routing.ModelInfo, error)

// concat joins what query returns for every provider.
func (a aggregated) concat(ctx context.Context, query modelsQuery) ([]routing.ModelInfo, error) {
	var all []routing.ModelInfo
	for _, p := range a {
		models, err := query(p, ctx)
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

// snapshot returns the current model list for routing decisions: configured
// models with checked status when a provider reports it, and what the server
// processes share.
func (c *catalog) snapshot(ctx context.Context, now time.Time) ([]routing.ModelInfo, error) {
	return c.merge(ctx, now, Provider.Models)
}

// lastKnown is snapshot for listings: it does not wait for providers.
func (c *catalog) lastKnown(ctx context.Context, now time.Time) ([]routing.ModelInfo, error) {
	return c.merge(ctx, now, Provider.LastKnownModels)
}

// merge builds the model list from what query reports.
func (c *catalog) merge(ctx context.Context, now time.Time, query modelsQuery) ([]routing.ModelInfo, error) {
	live := make(map[string]routing.ModelInfo)
	if c.provider != nil {
		reported, err := query(c.provider, ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: provider status: %v", task.ErrInternal, err)
		}
		for _, m := range reported {
			live[m.ID] = m
		}
	}
	shared, err := c.readShared(ctx, now)
	if err != nil {
		return nil, err
	}
	return c.describe(live, shared), nil
}

// describe lays the live and shared status over the configured models.
func (c *catalog) describe(live map[string]routing.ModelInfo, shared sharedView) []routing.ModelInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]routing.ModelInfo, 0, len(c.cfg.Models))
	for _, cfgModel := range c.cfg.Models {
		info := routing.ModelInfo{
			ID:              cfgModel.ID,
			Status:          routing.ModelAvailable,
			DifficultyRange: routing.DifficultyRange{Min: cfgModel.Min, Max: cfgModel.Max},
			Manual:          cfgModel.Manual,
			RunningTasks:    shared.queued[cfgModel.ID],
			TrackRecords:    shared.records[cfgModel.ID],
		}
		if l, ok := live[cfgModel.ID]; ok {
			info.Status = l.Status
			info.Quota = l.Quota
			info.QuotaUnit = l.QuotaUnit
			info.ResetsAt = l.ResetsAt
		}
		open := info.Status == routing.ModelAvailable || info.Status == routing.ModelChecking
		if until, ok := shared.resting[cfgModel.ID]; ok && open {
			info.Status = routing.ModelLimited
			info.ResetsAt = until
		}
		out = append(out, info)
	}
	return out
}

// sharedView is one reading of the shared state.
type sharedView struct {
	queued  map[string]int
	resting map[string]time.Time
	records map[string]map[task.Difficulty]routing.TrackRecord
}

// readShared reads what the server processes know about the models.
func (c *catalog) readShared(ctx context.Context, now time.Time) (sharedView, error) {
	var v sharedView
	var err error
	if v.queued, err = c.shared.QueueSizes(ctx); err != nil {
		return v, fmt.Errorf("%w: model queues: %v", task.ErrInternal, err)
	}
	if v.resting, err = c.shared.RestingModels(ctx, now); err != nil {
		return v, fmt.Errorf("%w: resting models: %v", task.ErrInternal, err)
	}
	if v.records, err = c.shared.TrackRecords(ctx, now.Add(-trackRecordWindow), abandonedDetail); err != nil {
		return v, fmt.Errorf("%w: track records: %v", task.ErrInternal, err)
	}
	return v, nil
}

// setModels replaces the configured models, in preference order.
func (c *catalog) setModels(models []ModelConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg.Models = append([]ModelConfig(nil), models...)
}

// ofProvider returns the configured models of a provider.
func (c *catalog) ofProvider(provider string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for _, m := range c.cfg.Models {
		if p, _ := splitModelID(m.ID); p == provider {
			ids = append(ids, m.ID)
		}
	}
	return ids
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
// queue, 0 meaning unlimited.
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
