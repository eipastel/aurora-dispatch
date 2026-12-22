package setup

import (
	"context"
	"os"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// addElsewhere changes the configuration file as another session would.
func addElsewhere(t *testing.T, path string, models ...string) {
	t.Helper()
	_, err := platform.Update(path, func(cfg *platform.File) error {
		cfg.Models = nil
		for _, id := range models {
			cfg.Models = append(cfg.Models, platform.ModelFile{ID: id, Min: "trivial", Max: "critical"})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRefreshAppliesTheChangeOfAnotherSession(t *testing.T) {
	h := newHarness(t)
	addElsewhere(t, h.path, "free/b", "free/a")
	if err := h.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if got := ids(h.engine); got != "free/b,free/a" {
		t.Errorf("models = %q, want free/b,free/a", got)
	}
}

// Applying the same configuration again would wake the resting keys.
func TestRefreshLeavesAnUnchangedConfigurationAlone(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.svc.AddModel(ctx, ModelInput{ID: "free/a", Min: "trivial", Max: "easy"}); err != nil {
		t.Fatal(err)
	}
	h.engine.models = nil // Shows whether the configuration is applied again.
	if err := h.svc.Refresh(); err != nil {
		t.Fatal(err)
	}
	if h.engine.models != nil {
		t.Error("an unchanged configuration was applied again")
	}
}

func TestRefreshKeepsTheConfigurationWhenTheFileIsUnusable(t *testing.T) {
	tests := []struct {
		name    string
		damage  func(path string) error
		wantErr bool
	}{
		{"missing", os.Remove, false},
		{"broken", func(p string) error { return os.WriteFile(p, []byte(`{"models": [`), 0o600) }, true},
		{"invalid", func(p string) error { return os.WriteFile(p, []byte(`{"store": "paper"}`), 0o600) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			addElsewhere(t, h.path, "free/a")
			if err := h.svc.Refresh(); err != nil {
				t.Fatal(err)
			}
			if err := tt.damage(h.path); err != nil {
				t.Fatal(err)
			}
			if err := h.svc.Refresh(); (err != nil) != tt.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tt.wantErr)
			}
			if got := ids(h.engine); got != "free/a" {
				t.Errorf("models = %q, want free/a kept", got)
			}
		})
	}
}
