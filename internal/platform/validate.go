package platform

import "fmt"

// Validate checks the configuration values. An empty model list is valid:
// the server runs and tells callers to configure a model.
func (f File) Validate() error {
	switch f.Store {
	case "sqlite", "memory":
	default:
		return fmt.Errorf("platform: unknown store %q", f.Store)
	}
	switch f.Runner {
	case "fake", "opencode":
	default:
		return fmt.Errorf("platform: unknown runner %q", f.Runner)
	}
	if s := f.OpenCode.StallTimeoutSeconds; s != nil && *s < 0 {
		return fmt.Errorf("platform: opencode.stall_timeout_seconds must not be negative, got %d", *s)
	}
	for _, m := range f.Models {
		// checking is what listings report while usage is read.
		if m.Status == "checking" {
			return fmt.Errorf("platform: model %q cannot be declared with status checking", m.ID)
		}
	}
	for provider, a := range f.Accounts {
		if err := a.validate(provider); err != nil {
			return err
		}
	}
	for provider, p := range f.Plans {
		if err := p.validate(provider); err != nil {
			return err
		}
	}
	for provider, c := range f.Credentials {
		if (c.KeysFile != "" || len(c.KeysEnv) > 0) && c.Env == "" {
			return fmt.Errorf("platform: credentials for %q need env, the variable the harness reads the key from", provider)
		}
	}
	return nil
}

// validate checks one account declaration.
func (a AccountFile) validate(provider string) error {
	switch a.Type {
	case "claude", "codex":
	case "command":
		if len(a.Command) == 0 {
			return fmt.Errorf("platform: account %q of type command needs a command", provider)
		}
	default:
		return fmt.Errorf("platform: account %q has unknown type %q (claude, codex or command)", provider, a.Type)
	}
	for _, p := range []float64{a.Limits.SessionPercent, a.Limits.WeeklyPercent} {
		if p < 0 || p > 100 {
			return fmt.Errorf("platform: account %q has a limit outside 0-100", provider)
		}
	}
	return nil
}
