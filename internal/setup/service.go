// Package setup changes the configuration while the server runs, so an agent
// can connect models, keys and usage caps through MCP tools instead of the
// user editing a file. Every change is validated, saved atomically to the
// config file and applied to the running server. Secrets are never accepted:
// keys are referenced by file or environment variable only.
package setup

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/eipastel/aurora-dispatch/internal/adapters/credentials"
	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/static"
	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

// Engine is the part of the core engine the service changes and reads.
type Engine interface {
	// SetModels replaces the configured models.
	SetModels(models []core.ModelConfig)
	// Models lists the configured models with their last known status.
	Models(ctx context.Context) ([]routing.ModelInfo, error)
}

// ClaudeAccounts receives the claude accounts of the configuration.
type ClaudeAccounts interface {
	// SetAccounts replaces the provider id to config dir mapping.
	SetAccounts(accounts map[string]string)
}

// PlanSink receives the billing plans of the configuration.
type PlanSink interface {
	// SetPlans replaces the known plans.
	SetPlans(plans []usageplan.Plan)
}

// Deps are the live parts of the server the service applies changes to.
type Deps struct {
	// ConfigPath is the config file every change is saved to.
	ConfigPath string
	// Engine receives the model list.
	Engine Engine
	// Provider reports the status of the configured models.
	Provider *static.Provider
	// Pool holds the provider keys.
	Pool *credentials.Pool
	// Guard holds the usage caps.
	Guard *usagecap.Guard
	// Claude receives the claude accounts.
	Claude ClaudeAccounts
	// Plans receives the billing plans; nil disables them.
	Plans PlanSink
	// Harness lists the model ids the harness can reach.
	Harness func(ctx context.Context) ([]string, error)
	// Logger receives diagnostics; nil discards them.
	Logger *slog.Logger
}

// Service applies and persists configuration changes.
type Service struct {
	deps Deps

	// changing keeps the running server on the last saved configuration when
	// several changes arrive at once.
	changing sync.Mutex

	mu          sync.Mutex
	appliedKeys map[string]bool
	appliedCaps map[string]bool
	// applied is the configuration the server runs on.
	applied platform.File
}

// New returns a service.
func New(deps Deps) *Service {
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.DiscardHandler)
	}
	return &Service{deps: deps, appliedKeys: map[string]bool{}, appliedCaps: map[string]bool{}}
}

// Apply makes the running server match cfg: models, provider keys, usage
// caps and claude accounts. It is called at startup and after every change,
// of this session or of another one.
func (s *Service) Apply(cfg platform.File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	models := make([]core.ModelConfig, 0, len(cfg.Models))
	declared := make([]static.Declared, 0, len(cfg.Models))
	for _, m := range cfg.Models {
		models = append(models, core.ModelConfig{ID: m.ID, Min: m.Min, Max: m.Max, MaxConcurrent: m.MaxConcurrent, Manual: m.Manual})
		declared = append(declared, static.Declared{ID: m.ID, Status: routing.ModelStatus(m.Status)})
	}
	s.deps.Engine.SetModels(models)
	s.deps.Provider.Set(declared...)
	s.applyKeys(cfg)
	s.applyCaps(cfg)
	s.applyPlans(cfg)
	s.applied = cfg
}

// applyKeys loads the configured keys and forgets removed providers.
func (s *Service) applyKeys(cfg platform.File) {
	for provider := range s.appliedKeys {
		if _, ok := cfg.Credentials[provider]; !ok {
			s.deps.Pool.Remove(provider)
			delete(s.appliedKeys, provider)
		}
	}
	for provider, source := range cfg.Credentials {
		keys, err := ReadKeys(source)
		if err != nil {
			s.deps.Logger.Error("reading provider keys failed; the provider falls back to the harness login", "provider", provider, "error", err)
			continue
		}
		if len(keys) == 0 {
			continue
		}
		s.deps.Pool.Add(provider, source.Env, keys)
		s.appliedKeys[provider] = true
		s.deps.Logger.Info("provider keys loaded", "provider", provider, "keys", len(keys))
	}
}

// applyCaps registers the usage caps and the claude accounts.
func (s *Service) applyCaps(cfg platform.File) {
	for provider := range s.appliedCaps {
		if _, ok := cfg.Accounts[provider]; !ok {
			s.deps.Guard.Remove(provider)
			delete(s.appliedCaps, provider)
		}
	}
	claude := map[string]string{}
	for provider, a := range cfg.Accounts {
		caps := usagecap.Caps{SessionPercent: a.Limits.SessionPercent, WeeklyPercent: a.Limits.WeeklyPercent}
		var source usagecap.Source
		switch a.Type {
		case "claude":
			source = usagecap.ClaudeSource{ConfigDir: a.ConfigDir, Model: a.ProbeModel}
			claude[provider] = a.ConfigDir
		case "codex":
			source = &usagecap.CodexProbeSource{}
		default:
			source = usagecap.CommandSource{Command: a.Command}
		}
		s.deps.Guard.Add(provider, caps, source)
		s.appliedCaps[provider] = true
		s.deps.Logger.Info("usage cap configured", "provider", provider, "session_percent", caps.SessionPercent, "weekly_percent", caps.WeeklyPercent)
	}
	s.deps.Claude.SetAccounts(claude)
}

// providerOf returns the provider part of a <provider>/<model> id.
func providerOf(id string) string {
	provider, _, _ := strings.Cut(id, "/")
	return provider
}

// change loads the config from disk (other sessions may have changed it),
// applies mutate, validates, saves and applies the result to the server.
func (s *Service) change(mutate func(cfg *platform.File) error) (platform.File, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	cfg, err := platform.Update(s.deps.ConfigPath, func(cfg *platform.File) error {
		if err := mutate(cfg); err != nil {
			return err
		}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("%w: %v", errInvalid, err)
		}
		return nil
	})
	if err != nil {
		return platform.File{}, err
	}
	s.Apply(cfg)
	return cfg, nil
}
