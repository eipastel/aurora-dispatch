package setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/opencode"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// ModelInput describes a model to add.
type ModelInput struct {
	// ID is <provider>/<model>.
	ID string
	// Min and Max bound the difficulty routed to the model.
	Min, Max string
	// MaxConcurrent bounds the queue of the model; 0 means unlimited.
	MaxConcurrent int
	// Manual keeps the model out of automatic routing: it runs only the
	// tasks that force it.
	Manual bool
	// Position is the 0-based place in the preference order; nil appends.
	Position *int
}

// AddModel validates and adds a model to the router's catalog. The order of
// the catalog is the preference order: put free models first.
func (s *Service) AddModel(ctx context.Context, in ModelInput) error {
	if _, err := task.ParseDifficulty(in.Min); err != nil {
		return err
	}
	if _, err := task.ParseDifficulty(in.Max); err != nil {
		return err
	}
	_, err := s.change(func(cfg *platform.File) error {
		for _, m := range cfg.Models {
			if m.ID == in.ID {
				return fmt.Errorf("%w: model %q is already configured; remove it first", errInvalid, in.ID)
			}
		}
		if a, ok := cfg.Accounts[providerOf(in.ID)]; !ok || a.Type != "claude" {
			if err := s.validateHarnessModel(ctx, in.ID); err != nil {
				return err
			}
		}
		entry := platform.ModelFile{ID: in.ID, Min: in.Min, Max: in.Max, MaxConcurrent: in.MaxConcurrent, Manual: in.Manual}
		at := len(cfg.Models)
		if in.Position != nil && *in.Position >= 0 && *in.Position < at {
			at = *in.Position
		}
		cfg.Models = append(cfg.Models[:at], append([]platform.ModelFile{entry}, cfg.Models[at:]...)...)
		return nil
	})
	return err
}

// validateHarnessModel checks the id against what the harness can reach.
func (s *Service) validateHarnessModel(ctx context.Context, id string) error {
	available, err := s.deps.Harness(ctx)
	if err != nil {
		return fmt.Errorf("listing the harness models: %w", err)
	}
	return opencode.ValidateModelID(available, id)
}

// RemoveModel removes a model from the catalog.
func (s *Service) RemoveModel(id string) error {
	_, err := s.change(func(cfg *platform.File) error {
		kept := cfg.Models[:0:0]
		for _, m := range cfg.Models {
			if m.ID != id {
				kept = append(kept, m)
			}
		}
		if len(kept) == len(cfg.Models) {
			return fmt.Errorf("%w: model %q is not configured", errInvalid, id)
		}
		cfg.Models = kept
		return nil
	})
	return err
}

// CredentialsInput says where a provider's keys come from.
type CredentialsInput struct {
	// Provider is the provider part of the model ids.
	Provider string
	// Env is the variable the harness reads the key from.
	Env string
	// KeysFile is a text file with one key per line, inside the user's home.
	KeysFile string
	// KeysEnv lists variables that each hold one key.
	KeysEnv []string
}

// SetCredentials registers where a provider's keys come from and loads them.
// It returns how many keys were found; the keys themselves are never
// returned.
func (s *Service) SetCredentials(in CredentialsInput) (int, error) {
	if in.Provider == "" || !envName.MatchString(in.Env) {
		return 0, fmt.Errorf("%w: provider and a valid env variable name are required", errInvalid)
	}
	for _, name := range in.KeysEnv {
		if !envName.MatchString(name) {
			return 0, fmt.Errorf("%w: %q is not a valid variable name", errInvalid, name)
		}
	}
	if in.KeysFile != "" {
		if err := checkKeysFile(in.KeysFile); err != nil {
			return 0, err
		}
	}
	source := platform.CredentialFile{Env: in.Env, KeysFile: in.KeysFile, KeysEnv: in.KeysEnv}
	keys, err := ReadKeys(source)
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, fmt.Errorf("%w: no keys found in keys_file or keys_env", errInvalid)
	}
	_, err = s.change(func(cfg *platform.File) error {
		if cfg.Credentials == nil {
			cfg.Credentials = map[string]platform.CredentialFile{}
		}
		cfg.Credentials[in.Provider] = source
		return nil
	})
	return len(keys), err
}

// RemoveCredentials forgets a provider's keys; it uses the harness login again.
func (s *Service) RemoveCredentials(provider string) error {
	_, err := s.change(func(cfg *platform.File) error {
		if _, ok := cfg.Credentials[provider]; !ok {
			return fmt.Errorf("%w: provider %q has no configured keys", errInvalid, provider)
		}
		delete(cfg.Credentials, provider)
		return nil
	})
	return err
}

// AccountInput describes a capped subscription account.
type AccountInput struct {
	// Provider is the provider part of the model ids it serves.
	Provider string
	// Type is "claude" or "codex".
	Type string
	// ConfigDir is the CLAUDE_CONFIG_DIR of a claude account.
	ConfigDir string
	// ProbeModel is the model of the usage probe of a claude account.
	ProbeModel string
	// SessionPercent and WeeklyPercent are the hard caps; 0 means no cap.
	SessionPercent, WeeklyPercent float64
}

// SetAccount declares or updates a capped account. The command type is not
// available here: it runs a program, so it can only be set in the config file.
func (s *Service) SetAccount(in AccountInput) error {
	if in.Provider == "" || strings.Contains(in.Provider, "/") {
		return fmt.Errorf("%w: provider must be the part of the model id before the slash", errInvalid)
	}
	if in.Type != "claude" && in.Type != "codex" {
		return fmt.Errorf("%w: type must be claude or codex", errInvalid)
	}
	_, err := s.change(func(cfg *platform.File) error {
		if cfg.Accounts == nil {
			cfg.Accounts = map[string]platform.AccountFile{}
		}
		cfg.Accounts[in.Provider] = platform.AccountFile{
			Type: in.Type, ConfigDir: in.ConfigDir, ProbeModel: in.ProbeModel,
			Limits: platform.LimitsFile{SessionPercent: in.SessionPercent, WeeklyPercent: in.WeeklyPercent},
		}
		return nil
	})
	return err
}

// RemoveAccount removes an account and its usage caps.
func (s *Service) RemoveAccount(provider string) error {
	_, err := s.change(func(cfg *platform.File) error {
		if _, ok := cfg.Accounts[provider]; !ok {
			return fmt.Errorf("%w: account %q is not configured", errInvalid, provider)
		}
		delete(cfg.Accounts, provider)
		return nil
	})
	return err
}
