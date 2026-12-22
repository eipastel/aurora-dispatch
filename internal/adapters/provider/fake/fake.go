// Package fake implements the core provider port with scriptable models for
// tests and for the M0 skeleton.
package fake

import (
	"context"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
)

// Provider reports a scriptable model list.
type Provider struct {
	mu     sync.Mutex
	models []routing.ModelInfo
}

// New returns a provider serving the given models.
func New(models ...routing.ModelInfo) *Provider {
	return &Provider{models: models}
}

// Simple builds one model info with the given id and range.
func Simple(id, minDiff, maxDiff string) routing.ModelInfo {
	return routing.ModelInfo{
		ID:              id,
		Status:          routing.ModelAvailable,
		DifficultyRange: routing.DifficultyRange{Min: minDiff, Max: maxDiff},
	}
}

// Models implements the provider port.
func (p *Provider) Models(_ context.Context) ([]routing.ModelInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]routing.ModelInfo, len(p.models))
	copy(out, p.models)
	return out, nil
}

// LastKnownModels implements the provider port: a fake never has to wait.
func (p *Provider) LastKnownModels(ctx context.Context) ([]routing.ModelInfo, error) {
	return p.Models(ctx)
}

// SetStatus changes the status of one model, for limit simulations.
func (p *Provider) SetStatus(id string, status routing.ModelStatus, resetsAt time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.models {
		if p.models[i].ID == id {
			p.models[i].Status = status
			p.models[i].ResetsAt = resetsAt
		}
	}
}

// SetQuota updates the quota report of one model.
func (p *Provider) SetQuota(id string, quota int64, unit string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.models {
		if p.models[i].ID == id {
			p.models[i].Quota = quota
			p.models[i].QuotaUnit = unit
		}
	}
}
