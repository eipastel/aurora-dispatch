// Package static implements the core provider port from configuration, for
// endpoints that do not expose quota APIs: models are declared available by
// default and quota is unknown.
package static

import (
	"context"
	"strings"
	"sync"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
)

// Declared is one model as configured by the operator. It is exported so
// the composition root can build it without knowing the internal shape.
type Declared struct {
	// ID is <provider>/<model>.
	ID string
	// Status is the configured availability, default available.
	Status routing.ModelStatus
}

// Provider serves the models declared in configuration.
type Provider struct {
	mu       sync.RWMutex
	models   []Declared
	restrict Restriction
	// lastKnown is restrict without waiting, for listings.
	lastKnown Restriction
}

// Restriction says why a provider cannot be used, or "" when it can.
type Restriction func(provider string) routing.ModelStatus

// New returns a provider reporting the given models with their statuses.
// Empty statuses become available.
func New(models ...Declared) *Provider {
	return NewWithRestriction(nil, nil, models...)
}

// NewWithRestriction is New with a check on the model's provider: a model
// whose provider reports a restriction (limited or capped) is listed with
// that status, so the router skips it until the restriction ends. A nil check
// or an empty status means unrestricted. lastKnown answers the same without
// waiting; nil means restrict already does.
func NewWithRestriction(restrict, lastKnown Restriction, models ...Declared) *Provider {
	if lastKnown == nil {
		lastKnown = restrict
	}
	return &Provider{models: normalize(models), restrict: restrict, lastKnown: lastKnown}
}

// normalize fills the default status of every declared model.
func normalize(models []Declared) []Declared {
	out := make([]Declared, 0, len(models))
	for _, m := range models {
		status := m.Status
		if status == "" {
			status = routing.ModelAvailable
		}
		out = append(out, Declared{ID: m.ID, Status: status})
	}
	return out
}

// Set replaces the declared models, for configuration changes while the
// server runs.
func (p *Provider) Set(models ...Declared) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.models = normalize(models)
}

// Models implements the provider port: every configured model is reported
// with its configured status; the catalog fills the difficulty range.
func (p *Provider) Models(_ context.Context) ([]routing.ModelInfo, error) {
	return p.report(p.restrict), nil
}

// LastKnownModels implements the provider port without waiting.
func (p *Provider) LastKnownModels(_ context.Context) ([]routing.ModelInfo, error) {
	return p.report(p.lastKnown), nil
}

// report lists the declared models under a restriction.
func (p *Provider) report(restrict Restriction) []routing.ModelInfo {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]routing.ModelInfo, 0, len(p.models))
	for _, m := range p.models {
		status := m.Status
		if status == routing.ModelAvailable && restrict != nil {
			if restricted := restrict(providerOf(m.ID)); restricted != "" {
				status = restricted
			}
		}
		out = append(out, routing.ModelInfo{
			ID:     m.ID,
			Status: status,
		})
	}
	return out
}

// providerOf returns the provider part of a <provider>/<model> id.
func providerOf(model string) string {
	provider, _, _ := strings.Cut(model, "/")
	return provider
}
