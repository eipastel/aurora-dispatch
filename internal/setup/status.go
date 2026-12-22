package setup

import (
	"context"
	"sort"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// ModelStatus is one configured model.
type ModelStatus struct {
	// ID is <provider>/<model>.
	ID string
	// Status is available, limited, capped, unavailable or checking.
	Status string
	// Min and Max are the difficulty bounds.
	Min, Max string
	// Manual tells that the model runs only the tasks that force it.
	Manual bool
}

// CredentialStatus is the key pool of one provider.
type CredentialStatus struct {
	// Provider is the provider id.
	Provider string
	// Env is the variable the harness reads the key from.
	Env string
	// Keys is how many keys are loaded and Resting how many are rate limited.
	Keys, Resting int
}

// AccountStatus is a capped account and its current usage.
type AccountStatus struct {
	// Provider is the provider id and Type its kind.
	Provider, Type string
	// SessionCap and WeeklyCap are the hard caps in percent.
	SessionCap, WeeklyCap float64
	// UsageKnown tells whether a reading exists; the percentages follow.
	UsageKnown                    bool
	SessionPercent, WeeklyPercent float64
	// BlockedReason is why the account is blocked, empty when it is usable.
	BlockedReason string
	// Checking tells that the usage is being read right now.
	Checking bool
}

// Status is the picture of the whole setup.
type Status struct {
	// ConfigPath is the config file.
	ConfigPath string
	// Models lists the catalog in preference order.
	Models []ModelStatus
	// Credentials lists the providers with several keys.
	Credentials []CredentialStatus
	// Accounts lists the capped accounts.
	Accounts []AccountStatus
}

// Status reports the configured models, keys and caps with their last known
// state. It answers at once; missing usage is read in the background.
func (s *Service) Status(ctx context.Context) (Status, error) {
	cfg, err := platform.Load(s.deps.ConfigPath)
	if err != nil {
		return Status{}, err
	}
	out := Status{ConfigPath: s.deps.ConfigPath}
	models, err := s.deps.Engine.Models(ctx)
	if err != nil {
		return Status{}, err
	}
	for _, m := range models {
		out.Models = append(out.Models, ModelStatus{ID: m.ID, Status: string(m.Status), Min: m.DifficultyRange.Min, Max: m.DifficultyRange.Max, Manual: m.Manual})
	}
	for _, provider := range sortedKeys(cfg.Credentials) {
		keys, resting := s.deps.Pool.Stats(provider)
		out.Credentials = append(out.Credentials, CredentialStatus{Provider: provider, Env: cfg.Credentials[provider].Env, Keys: keys, Resting: resting})
	}
	for _, provider := range sortedKeys(cfg.Accounts) {
		a := cfg.Accounts[provider]
		view := s.deps.Guard.Peek(provider)
		out.Accounts = append(out.Accounts, AccountStatus{
			Provider: provider, Type: a.Type,
			SessionCap: a.Limits.SessionPercent, WeeklyCap: a.Limits.WeeklyPercent,
			UsageKnown: view.Known, SessionPercent: view.Reading.SessionPercent, WeeklyPercent: view.Reading.WeeklyPercent,
			BlockedReason: view.Reason, Checking: view.Checking,
		})
	}
	return out, nil
}

// ProviderSummary counts the models of one provider.
type ProviderSummary struct {
	// Provider is the provider id.
	Provider string
	// Available counts the models the harness can reach and Configured how
	// many of them are already in the catalog.
	Available, Configured int
	// Models lists the ids, only when a single provider was asked for.
	Models []string
}

// Discover lists what the harness can reach, grouped by provider. With a
// provider it also lists that provider's model ids.
func (s *Service) Discover(ctx context.Context, provider string) ([]ProviderSummary, error) {
	available, err := s.deps.Harness(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := platform.Load(s.deps.ConfigPath)
	if err != nil {
		return nil, err
	}
	configured := map[string]bool{}
	for _, m := range cfg.Models {
		configured[m.ID] = true
	}
	byProvider := map[string]*ProviderSummary{}
	for _, id := range available {
		p := providerOf(id)
		if provider != "" && p != provider {
			continue
		}
		sum := byProvider[p]
		if sum == nil {
			sum = &ProviderSummary{Provider: p}
			byProvider[p] = sum
		}
		sum.Available++
		if configured[id] {
			sum.Configured++
		}
		if provider != "" {
			sum.Models = append(sum.Models, id)
		}
	}
	out := make([]ProviderSummary, 0, len(byProvider))
	for _, sum := range byProvider {
		out = append(out, *sum)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Provider < out[j].Provider })
	return out, nil
}

// sortedKeys returns the map keys in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
