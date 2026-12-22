package cli

import (
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/platform"
)

func TestModelsLifecycle(t *testing.T) {
	e := newEnv(t)
	e.useFakeHarness(t)
	steps := []struct {
		name     string
		args     []string
		want     string // substring of stdout
		wantFail string // substring of the error
	}{
		{name: "empty list", args: []string{"list"}, want: "no models configured"},
		{name: "available", args: []string{"available"}, want: "free/alpha\nfree/limited\nfree/broken\n"},
		{name: "add", args: []string{"add", "free/alpha", "--min", "trivial", "--max=critical", "--max-concurrent", "2"}, want: "added free/alpha (difficulty trivial..critical)"},
		{name: "add twice", args: []string{"add", "free/alpha", "--min", "trivial", "--max", "critical"}, wantFail: "already configured"},
		{name: "add unreachable", args: []string{"add", "free/none", "--min", "trivial", "--max", "critical"}, wantFail: "not reachable"},
		{name: "add without bounds", args: []string{"add", "free/limited"}, wantFail: "required difficulty bounds"},
		{name: "add bad difficulty", args: []string{"add", "free/limited", "--min", "tiny", "--max", "critical"}, wantFail: "tiny"},
		{name: "add bad number", args: []string{"add", "free/limited", "--max-concurrent", "x"}, wantFail: "must be a number"},
		{name: "add without id", args: []string{"add"}, wantFail: "usage:"},
		{name: "list", args: []string{"list"}, want: "free/alpha\tmin=trivial max=critical max-concurrent=2"},
		{name: "add manual", args: []string{"add", "free/limited", "--min", "trivial", "--max", "critical", "--manual"}, want: "added free/limited"},
		{name: "list manual", args: []string{"list"}, want: "free/limited\tmin=trivial max=critical manual\n"},
		{name: "test ok", args: []string{"test", "free/alpha"}, want: "model free/alpha: ok in"},
		{name: "test limited", args: []string{"test", "free/limited"}, wantFail: "rate limited"},
		{name: "test broken", args: []string{"test", "free/broken"}, wantFail: "model not found"},
		{name: "test without id", args: []string{"test"}, wantFail: "usage:"},
		{name: "remove", args: []string{"remove", "free/alpha"}, want: "removed free/alpha"},
		{name: "remove twice", args: []string{"remove", "free/alpha"}, wantFail: "not configured"},
		{name: "unknown flag", args: []string{"list", "--nope"}, wantFail: "unknown flag"},
		{name: "unknown command", args: []string{"rename"}, wantFail: "unknown models command"},
	}
	for _, step := range steps {
		out, err := e.run(t, Models, step.args...)
		switch {
		case step.wantFail != "":
			if err == nil || !strings.Contains(err.Error(), step.wantFail) {
				t.Errorf("%s: err = %v, want %q", step.name, err, step.wantFail)
			}
		case err != nil || !strings.Contains(out, step.want):
			t.Errorf("%s: out = %q, err = %v, want %q", step.name, out, err, step.want)
		}
	}
	if err := Models(nil); err == nil {
		t.Error("models without a subcommand must fail")
	}
}

// Without --config, --state-dir selects its own configuration for reading
// and for writing, and the user's main one is left alone.
func TestStateDirHasItsOwnConfig(t *testing.T) {
	e := newEnv(t)
	main, err := platform.ConfigPath("", "")
	if err != nil {
		t.Fatal(err)
	}
	for path, id := range map[string]string{main: "p/main", e.config: "p/other"} {
		cfg := platform.Default()
		cfg.Models = []platform.ModelFile{{ID: id, Min: "trivial", Max: "easy"}}
		if err := platform.Save(path, cfg); err != nil {
			t.Fatal(err)
		}
	}
	if err := Models([]string{"remove", "p/other", "--state-dir", e.state}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	for path, want := range map[string]int{main: 1, e.config: 0} {
		if cfg, err := platform.Load(path); err != nil || len(cfg.Models) != want {
			t.Errorf("%s has %d models, %v; want %d", path, len(cfg.Models), err, want)
		}
	}
}
