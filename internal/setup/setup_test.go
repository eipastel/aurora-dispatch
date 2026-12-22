package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/adapters/credentials"
	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/static"
	"github.com/eipastel/aurora-dispatch/internal/adapters/usagecap"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/usageplan"
)

type fakeEngine struct{ models []core.ModelConfig }

func (f *fakeEngine) SetModels(m []core.ModelConfig) { f.models = m }
func (f *fakeEngine) Models(context.Context) ([]routing.ModelInfo, error) {
	var out []routing.ModelInfo
	for _, m := range f.models {
		out = append(out, routing.ModelInfo{ID: m.ID, Status: routing.ModelAvailable, DifficultyRange: routing.DifficultyRange{Min: m.Min, Max: m.Max}})
	}
	return out, nil
}

type fakeClaude struct{ accounts map[string]string }

func (f *fakeClaude) SetAccounts(a map[string]string) { f.accounts = a }

type harness struct {
	svc    *Service
	engine *fakeEngine
	claude *fakeClaude
	pool   *credentials.Pool
	home   string
	path   string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, "config.json")
	if err := platform.Save(path, platform.Default()); err != nil {
		t.Fatal(err)
	}
	h := &harness{engine: &fakeEngine{}, claude: &fakeClaude{}, pool: credentials.New(0, nil), home: home, path: path}
	h.svc = New(Deps{
		ConfigPath: path,
		Engine:     h.engine,
		Provider:   static.New(),
		Pool:       h.pool,
		Guard:      usagecap.New(0, nil, nil),
		Claude:     h.claude,
		Harness: func(context.Context) ([]string, error) {
			return []string{"free/a", "free/b", "paid/c"}, nil
		},
	})
	return h
}

func ids(e *fakeEngine) string {
	var out []string
	for _, m := range e.models {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

func TestAddManualModel(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.AddModel(context.Background(), ModelInput{ID: "paid/c", Min: "trivial", Max: "critical", Manual: true}); err != nil {
		t.Fatal(err)
	}
	if len(h.engine.models) != 1 || !h.engine.models[0].Manual {
		t.Errorf("engine models = %+v, want paid/c manual", h.engine.models)
	}
	saved, err := platform.Load(h.path)
	if err != nil || len(saved.Models) != 1 || !saved.Models[0].Manual {
		t.Errorf("saved models = %+v, err=%v; want paid/c manual", saved.Models, err)
	}
}

func TestAddModelOrdersAndPersists(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first := 0
	for _, in := range []ModelInput{
		{ID: "paid/c", Min: "hard", Max: "critical"},
		{ID: "free/a", Min: "trivial", Max: "medium", Position: &first},
	} {
		if err := h.svc.AddModel(ctx, in); err != nil {
			t.Fatalf("add %s: %v", in.ID, err)
		}
	}
	if got := ids(h.engine); got != "free/a,paid/c" {
		t.Errorf("order = %s, want free/a,paid/c", got)
	}
	saved, err := platform.Load(h.path)
	if err != nil || len(saved.Models) != 2 || saved.Models[0].ID != "free/a" {
		t.Errorf("saved config = %+v, err=%v", saved.Models, err)
	}
	if err := h.svc.AddModel(ctx, ModelInput{ID: "free/a", Min: "trivial", Max: "easy"}); err == nil {
		t.Error("a duplicate must be rejected")
	}
	if err := h.svc.AddModel(ctx, ModelInput{ID: "ghost/x", Min: "trivial", Max: "easy"}); err == nil {
		t.Error("a model the harness cannot reach must be rejected")
	}
	if err := h.svc.AddModel(ctx, ModelInput{ID: "free/b", Min: "huge", Max: "easy"}); err == nil {
		t.Error("an unknown difficulty must be rejected")
	}
	if err := h.svc.RemoveModel("free/a"); err != nil || ids(h.engine) != "paid/c" {
		t.Errorf("remove: err=%v models=%s", err, ids(h.engine))
	}
	if err := h.svc.RemoveModel("free/a"); err == nil {
		t.Error("removing a missing model must fail")
	}
}

func TestSetCredentialsLoadsKeysWithoutExposingThem(t *testing.T) {
	h := newHarness(t)
	keys := filepath.Join(h.home, "keys.txt")
	if err := os.WriteFile(keys, []byte("# comment\nsecret-one\n\nsecret-two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := h.svc.SetCredentials(CredentialsInput{Provider: "google", Env: "GEMINI_API_KEY", KeysFile: keys})
	if err != nil || n != 2 {
		t.Fatalf("keys = %d, err = %v", n, err)
	}
	lease, ok := h.pool.Acquire("google")
	if !ok || len(lease.Env()) != 1 || !strings.HasPrefix(lease.Env()[0], "GEMINI_API_KEY=secret-") {
		t.Fatalf("pool did not get the keys: %v %v", lease, ok)
	}
	st, err := h.svc.Status(context.Background())
	if err != nil || len(st.Credentials) != 1 || st.Credentials[0].Keys != 2 {
		t.Fatalf("status = %+v, err = %v", st.Credentials, err)
	}
	if strings.Contains(strings.Join([]string{st.ConfigPath}, ""), "secret") {
		t.Error("status must not carry keys")
	}
	data, _ := os.ReadFile(h.path)
	if strings.Contains(string(data), "secret-one") {
		t.Error("the config file must hold the path, never the keys")
	}
	if err := h.svc.RemoveCredentials("google"); err != nil {
		t.Fatal(err)
	}
	if keys, _ := h.pool.Stats("google"); keys != 0 {
		t.Errorf("keys after remove = %d", keys)
	}
}

func TestSetCredentialsRefusesUnsafeSources(t *testing.T) {
	h := newHarness(t)
	outside := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(outside, []byte("k1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spaced := filepath.Join(h.home, "notkeys.txt")
	if err := os.WriteFile(spaced, []byte("this is a private note, not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]CredentialsInput{
		"outside home":   {Provider: "p", Env: "X_KEY", KeysFile: outside},
		"not a key list": {Provider: "p", Env: "X_KEY", KeysFile: spaced},
		"relative path":  {Provider: "p", Env: "X_KEY", KeysFile: "keys.txt"},
		"bad env name":   {Provider: "p", Env: "bad name", KeysFile: spaced},
		"no source":      {Provider: "p", Env: "X_KEY"},
	} {
		if _, err := h.svc.SetCredentials(in); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestSetAccountAppliesCapsAndClaudeAccounts(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.SetAccount(AccountInput{Provider: "friend", Type: "command"}); err == nil {
		t.Error("the command type must not be settable through the service")
	}
	err := h.svc.SetAccount(AccountInput{Provider: "friend", Type: "claude", ConfigDir: "/x/.claude-friend", SessionPercent: 50, WeeklyPercent: 35})
	if err != nil {
		t.Fatal(err)
	}
	if h.claude.accounts["friend"] != "/x/.claude-friend" {
		t.Errorf("claude accounts = %v", h.claude.accounts)
	}
	if err := h.svc.AddModel(context.Background(), ModelInput{ID: "friend/some-model", Min: "easy", Max: "hard"}); err != nil {
		t.Errorf("a model of a claude account needs no harness listing: %v", err)
	}
	if err := h.svc.RemoveAccount("friend"); err != nil || len(h.claude.accounts) != 0 {
		t.Errorf("remove: err=%v accounts=%v", err, h.claude.accounts)
	}
}

func TestDiscoverGroupsByProvider(t *testing.T) {
	h := newHarness(t)
	if err := h.svc.AddModel(context.Background(), ModelInput{ID: "free/a", Min: "trivial", Max: "easy"}); err != nil {
		t.Fatal(err)
	}
	sums, err := h.svc.Discover(context.Background(), "")
	if err != nil || len(sums) != 2 || sums[0].Provider != "free" || sums[0].Available != 2 || sums[0].Configured != 1 || sums[0].Models != nil {
		t.Fatalf("summary = %+v, err = %v", sums, err)
	}
	one, _ := h.svc.Discover(context.Background(), "free")
	if len(one) != 1 || len(one[0].Models) != 2 {
		t.Errorf("single provider = %+v", one)
	}
}

func TestSetPlanValidatesAndApplies(t *testing.T) {
	h := newHarness(t)
	sink := &planSink{}
	h.svc.deps.Plans = sink
	if err := h.svc.SetPlan(PlanInput{Provider: "p", Kind: "credits"}); err == nil {
		t.Error("a credits plan without budget and rates must be refused")
	}
	err := h.svc.SetPlan(PlanInput{Provider: "p", Label: "Lite", Kind: "credits", CreditsBudget: 100, RenewDay: 20,
		Rates: map[string]platform.RateFile{"p/m": {Input: 3, CacheRead: 1, Output: 6}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sink.plans) != 1 || sink.plans[0].Budget != 100 || sink.plans[0].Rates["p/m"].Output != 6 {
		t.Errorf("applied plans = %+v", sink.plans)
	}
	if err := h.svc.RemovePlan("p"); err != nil || len(sink.plans) != 0 {
		t.Errorf("remove: err=%v plans=%v", err, sink.plans)
	}
}

type planSink struct{ plans []usageplan.Plan }

func (p *planSink) SetPlans(plans []usageplan.Plan) { p.plans = plans }

// Agents call add_model several times at once, and every open session has its
// own server on the same file.
func TestParallelChangesKeepEveryModel(t *testing.T) {
	h := newHarness(t)
	deps := h.svc.deps
	deps.Engine, deps.Claude = &fakeEngine{}, &fakeClaude{}
	other := New(deps)
	ids, err := h.svc.deps.Harness(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i, id := range ids {
		svc := h.svc
		if i%2 == 1 {
			svc = other
		}
		wg.Go(func() {
			if err := svc.AddModel(context.Background(), ModelInput{ID: id, Min: "trivial", Max: "easy"}); err != nil {
				t.Errorf("add %s: %v", id, err)
			}
		})
	}
	wg.Wait()
	cfg, err := platform.Load(h.path)
	if err != nil || len(cfg.Models) != len(ids) {
		t.Errorf("%d of %d models kept, %v", len(cfg.Models), len(ids), err)
	}
}
