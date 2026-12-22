package static

import (
	"context"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
)

func TestModelWithoutUsableCredentialIsLimited(t *testing.T) {
	p := NewWithRestriction(func(provider string) routing.ModelStatus {
		switch provider {
		case "google":
			return routing.ModelLimited
		case "claude-friend":
			return routing.ModelCapped
		}
		return ""
	}, nil,
		Declared{ID: "google/gemini-flash"},
		Declared{ID: "claude-friend/sonnet"},
		Declared{ID: "opencode/big-pickle"},
	)
	models, err := p.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]routing.ModelStatus{}
	for _, m := range models {
		got[m.ID] = m.Status
	}
	if got["google/gemini-flash"] != routing.ModelLimited {
		t.Errorf("google status = %s, want limited", got["google/gemini-flash"])
	}
	if got["claude-friend/sonnet"] != routing.ModelCapped {
		t.Errorf("claude-friend status = %s, want capped", got["claude-friend/sonnet"])
	}
	if got["opencode/big-pickle"] != routing.ModelAvailable {
		t.Errorf("opencode status = %s, want available", got["opencode/big-pickle"])
	}
}
