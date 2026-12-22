package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/platform"
	"github.com/eipastel/aurora-dispatch/internal/setup"
)

// Configurator changes the configuration of the running server. It is
// implemented by the setup service and defined here, where it is consumed.
type Configurator interface {
	// Status reports the models, keys and caps with live state.
	Status(ctx context.Context) (setup.Status, error)
	// Discover lists what the harness can reach, grouped by provider.
	Discover(ctx context.Context, provider string) ([]setup.ProviderSummary, error)
	// AddModel adds a model to the catalog.
	AddModel(ctx context.Context, in setup.ModelInput) error
	// RemoveModel removes a model from the catalog.
	RemoveModel(id string) error
	// SetCredentials registers where a provider's keys come from.
	SetCredentials(in setup.CredentialsInput) (int, error)
	// RemoveCredentials forgets a provider's keys.
	RemoveCredentials(provider string) error
	// SetAccount declares a capped account.
	SetAccount(in setup.AccountInput) error
	// RemoveAccount removes an account and its caps.
	RemoveAccount(provider string) error
	// SetPlan declares how a provider is billed.
	SetPlan(in setup.PlanInput) error
	// RemovePlan forgets a provider's billing plan.
	RemovePlan(provider string) error
	// Refresh applies what other sessions changed in the configuration.
	Refresh() error
}

// WithConfigurator enables the setup tools on the server.
func WithConfigurator(c Configurator) Option {
	return func(s *Server) { s.setup = c }
}

// Option configures the server.
type Option func(*Server)

// registerSetupTools adds the configuration tools.
func (s *Server) registerSetupTools() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "setup_status",
		Description: "Show how aurora-dispatch is set up: models in preference order with their status (available, limited, capped, unavailable, checking), provider key pools and capped accounts with their last known usage. It answers at once: checking means the usage is being read, so call again shortly if you need the figure. Call it first when asked to connect or fix models.",
	}, s.setupStatus)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "discover_models",
		Description: "List the models the harness can reach, grouped by provider, with how many are already configured. Pass a provider to list its model ids. Providers must be logged in through the harness first (opencode auth login), which only the user can do.",
	}, s.discoverModels)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "add_model",
		Description: "Add a model to the catalog with the difficulty range it should receive. The catalog order is the preference order, so put free models first (position 0) and paid ones last. Nothing is built in: every model comes from this tool or the config file.",
	}, s.addModel)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "remove_model",
		Description: "Remove a model from the catalog.",
	}, s.removeModel)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "set_credentials",
		Description: "Register where several API keys of a provider come from, so runs rotate over them and a rate-limited key rests. Give keys_file (a text file inside the user's home, one key per line) or keys_env (variable names). Never pass a key itself: it is refused. env is the variable the harness reads the provider key from.",
	}, s.setCredentials)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "remove_credentials",
		Description: "Forget a provider's key pool; it uses the harness login again.",
	}, s.removeCredentials)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "set_account_cap",
		Description: "Cap a subscription account at a percentage of its session (about 5 hours) and weekly window, whoever uses it. type claude runs workers on that Claude Code login (config_dir) and reads its usage; type codex caps the ChatGPT login the harness uses. A capped account is never used, even when a task forces its model. If its usage cannot be read it is blocked.",
	}, s.setAccountCap)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "set_plan",
		Description: "Tell Aurora how a provider is billed so get_usage can say how much of the plan was used. kind credits: a monthly credits_budget plus rates (credits per token, per model id: input for uncached prompt tokens, cache_read, output) and renew_day. kind subscription: a flat plan with no per-token price. Copy the rates from the provider's plan documentation.",
	}, s.setPlan)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "remove_plan",
		Description: "Forget how a provider is billed.",
	}, s.removePlan)
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "remove_account_cap",
		Description: "Remove an account and its usage caps.",
	}, s.removeAccountCap)
}

// setupOut is the shared result of the setup tools that change something.
type setupOut struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// done renders a successful change.
func done(message string) (*mcp.CallToolResult, setupOut, error) {
	return nil, setupOut{OK: true, Message: message}, nil
}

// emptyIn is the input of tools without arguments.
type emptyIn struct{}

// setupStatusOut is the setup_status output.
type setupStatusOut struct {
	ConfigPath   string          `json:"config_path"`
	UpdateNotice string          `json:"update_notice,omitempty"`
	Models       []statusModel   `json:"models"`
	Credentials  []statusKeys    `json:"credentials"`
	Accounts     []statusAccount `json:"accounts"`
}

type statusModel struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Min    string `json:"min"`
	Max    string `json:"max"`
	Manual bool   `json:"manual,omitempty"`
}

type statusKeys struct {
	Provider string `json:"provider"`
	Env      string `json:"env"`
	Keys     int    `json:"keys"`
	Resting  int    `json:"resting"`
}

type statusAccount struct {
	Provider       string  `json:"provider"`
	Type           string  `json:"type"`
	SessionCap     float64 `json:"session_cap_percent"`
	WeeklyCap      float64 `json:"weekly_cap_percent"`
	SessionPercent float64 `json:"session_percent,omitempty"`
	WeeklyPercent  float64 `json:"weekly_percent,omitempty"`
	Blocked        string  `json:"blocked_reason,omitempty"`
	Checking       bool    `json:"checking,omitempty"`
}

// setupStatus reports the whole setup.
func (s *Server) setupStatus(ctx context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, setupStatusOut, error) {
	st, err := s.setup.Status(ctx)
	if err != nil {
		return failErr[setupStatusOut](err)
	}
	out := setupStatusOut{ConfigPath: st.ConfigPath, UpdateNotice: s.updateNotice(ctx), Models: []statusModel{}, Credentials: []statusKeys{}, Accounts: []statusAccount{}}
	for _, m := range st.Models {
		out.Models = append(out.Models, statusModel{ID: m.ID, Status: m.Status, Min: m.Min, Max: m.Max, Manual: m.Manual})
	}
	for _, c := range st.Credentials {
		out.Credentials = append(out.Credentials, statusKeys{Provider: c.Provider, Env: c.Env, Keys: c.Keys, Resting: c.Resting})
	}
	for _, a := range st.Accounts {
		sa := statusAccount{Provider: a.Provider, Type: a.Type, SessionCap: a.SessionCap, WeeklyCap: a.WeeklyCap, Blocked: a.BlockedReason, Checking: a.Checking}
		if a.UsageKnown {
			sa.SessionPercent, sa.WeeklyPercent = a.SessionPercent, a.WeeklyPercent
		}
		out.Accounts = append(out.Accounts, sa)
	}
	return nil, out, nil
}

// discoverIn is the discover_models input.
type discoverIn struct {
	Provider string `json:"provider,omitempty" jsonschema:"Provider to list the model ids of. Omit for a summary of every provider."`
}

// discoverOut is the discover_models output.
type discoverOut struct {
	Providers []discoverProvider `json:"providers"`
}

type discoverProvider struct {
	Provider   string   `json:"provider"`
	Available  int      `json:"available"`
	Configured int      `json:"configured"`
	Models     []string `json:"models,omitempty"`
}

// discoverModels lists what the harness can reach.
func (s *Server) discoverModels(ctx context.Context, _ *mcp.CallToolRequest, in discoverIn) (*mcp.CallToolResult, discoverOut, error) {
	sums, err := s.setup.Discover(ctx, in.Provider)
	if err != nil {
		return failErr[discoverOut](err)
	}
	out := discoverOut{Providers: []discoverProvider{}}
	for _, p := range sums {
		out.Providers = append(out.Providers, discoverProvider{Provider: p.Provider, Available: p.Available, Configured: p.Configured, Models: p.Models})
	}
	return nil, out, nil
}

// addModelIn is the add_model input.
type addModelIn struct {
	ID            string `json:"id" jsonschema:"Model id, <provider>/<model>, as listed by discover_models."`
	Min           string `json:"min" jsonschema:"Easiest difficulty routed to it: trivial, easy, medium, hard or critical."`
	Max           string `json:"max" jsonschema:"Hardest difficulty routed to it."`
	MaxConcurrent int    `json:"max_concurrent,omitempty" jsonschema:"How many tasks may run at once on this model; 0 or omitted means unlimited."`
	Manual        bool   `json:"manual,omitempty" jsonschema:"Never pick this model automatically: it runs only the tasks that force it with model."`
	Position      *int   `json:"position,omitempty" jsonschema:"0-based place in the preference order; omit to append at the end."`
}

// addModel adds a model.
func (s *Server) addModel(ctx context.Context, _ *mcp.CallToolRequest, in addModelIn) (*mcp.CallToolResult, setupOut, error) {
	if err := s.setup.AddModel(ctx, setup.ModelInput{ID: in.ID, Min: in.Min, Max: in.Max, MaxConcurrent: in.MaxConcurrent, Manual: in.Manual, Position: in.Position}); err != nil {
		return failErr[setupOut](err)
	}
	return done("added " + in.ID)
}

// idIn is the input of tools addressing one model or provider.
type idIn struct {
	ID string `json:"id" jsonschema:"The model id or provider id."`
}

// removeModel removes a model.
func (s *Server) removeModel(_ context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, setupOut, error) {
	if err := s.setup.RemoveModel(in.ID); err != nil {
		return failErr[setupOut](err)
	}
	return done("removed " + in.ID)
}

// credentialsIn is the set_credentials input.
type credentialsIn struct {
	Provider string   `json:"provider" jsonschema:"Provider id, the part of the model id before the slash."`
	Env      string   `json:"env" jsonschema:"Environment variable the harness reads this provider's key from, for example GEMINI_API_KEY."`
	KeysFile string   `json:"keys_file,omitempty" jsonschema:"Absolute path of a text file in the user's home with one key per line."`
	KeysEnv  []string `json:"keys_env,omitempty" jsonschema:"Names of environment variables that each hold one key."`
}

// credentialsOut is the set_credentials output.
type credentialsOut struct {
	OK   bool `json:"ok"`
	Keys int  `json:"keys"`
}

// setCredentials registers a provider's key sources.
func (s *Server) setCredentials(_ context.Context, _ *mcp.CallToolRequest, in credentialsIn) (*mcp.CallToolResult, credentialsOut, error) {
	n, err := s.setup.SetCredentials(setup.CredentialsInput{Provider: in.Provider, Env: in.Env, KeysFile: in.KeysFile, KeysEnv: in.KeysEnv})
	if err != nil {
		return failErr[credentialsOut](err)
	}
	return nil, credentialsOut{OK: true, Keys: n}, nil
}

// removeCredentials forgets a provider's keys.
func (s *Server) removeCredentials(_ context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, setupOut, error) {
	if err := s.setup.RemoveCredentials(in.ID); err != nil {
		return failErr[setupOut](err)
	}
	return done("removed the keys of " + in.ID)
}

// accountIn is the set_account_cap input.
type accountIn struct {
	Provider       string  `json:"provider" jsonschema:"Provider id of the account, the part of the model ids before the slash."`
	Type           string  `json:"type" jsonschema:"claude or codex."`
	ConfigDir      string  `json:"config_dir,omitempty" jsonschema:"CLAUDE_CONFIG_DIR of a claude account."`
	ProbeModel     string  `json:"probe_model,omitempty" jsonschema:"Model of the small request that reads a claude account's usage; omit for the account default."`
	SessionPercent float64 `json:"session_percent,omitempty" jsonschema:"Hard cap of the session window in percent; 0 or omitted means no cap."`
	WeeklyPercent  float64 `json:"weekly_percent,omitempty" jsonschema:"Hard cap of the weekly window in percent; 0 or omitted means no cap."`
}

// setAccountCap declares a capped account.
func (s *Server) setAccountCap(_ context.Context, _ *mcp.CallToolRequest, in accountIn) (*mcp.CallToolResult, setupOut, error) {
	err := s.setup.SetAccount(setup.AccountInput{
		Provider: in.Provider, Type: in.Type, ConfigDir: in.ConfigDir, ProbeModel: in.ProbeModel,
		SessionPercent: in.SessionPercent, WeeklyPercent: in.WeeklyPercent,
	})
	if err != nil {
		return failErr[setupOut](err)
	}
	return done("capped " + in.Provider)
}

// removeAccountCap removes an account.
func (s *Server) removeAccountCap(_ context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, setupOut, error) {
	if err := s.setup.RemoveAccount(in.ID); err != nil {
		return failErr[setupOut](err)
	}
	return done("removed the cap of " + in.ID)
}

// planIn is the set_plan input.
type planIn struct {
	Provider      string              `json:"provider" jsonschema:"Provider id, the part of the model ids before the slash."`
	Label         string              `json:"label,omitempty" jsonschema:"Human name of the plan, for example its tier."`
	Kind          string              `json:"kind" jsonschema:"credits or subscription."`
	CreditsBudget int64               `json:"credits_budget,omitempty" jsonschema:"Credits included per period (credits plans)."`
	RenewDay      int                 `json:"renew_day,omitempty" jsonschema:"Day of the month the period restarts, 1 to 28; omit for 1."`
	Rates         map[string]rateJSON `json:"rates,omitempty" jsonschema:"Credits per token for each full model id (credits plans)."`
	MaxPercent    float64             `json:"max_percent,omitempty" jsonschema:"Hard cap in percent of the budget: at the cap the provider is no longer used. Leave headroom, the estimate counts only what Aurora ran. 0 or omitted means no cap."`
}

// rateJSON is the credit price of one model per token.
type rateJSON struct {
	Input      float64 `json:"input" jsonschema:"Credits per uncached prompt token."`
	CacheRead  float64 `json:"cache_read" jsonschema:"Credits per cached prompt token."`
	CacheWrite float64 `json:"cache_write,omitempty" jsonschema:"Credits per token written to the cache."`
	Output     float64 `json:"output" jsonschema:"Credits per generated token; reasoning tokens count as output."`
}

// setPlan declares a provider's billing plan.
func (s *Server) setPlan(_ context.Context, _ *mcp.CallToolRequest, in planIn) (*mcp.CallToolResult, setupOut, error) {
	rates := make(map[string]platform.RateFile, len(in.Rates))
	for model, r := range in.Rates {
		rates[model] = platform.RateFile{Input: r.Input, CacheRead: r.CacheRead, CacheWrite: r.CacheWrite, Output: r.Output}
	}
	err := s.setup.SetPlan(setup.PlanInput{
		Provider: in.Provider, Label: in.Label, Kind: in.Kind,
		CreditsBudget: in.CreditsBudget, RenewDay: in.RenewDay, Rates: rates, MaxPercent: in.MaxPercent,
	})
	if err != nil {
		return failErr[setupOut](err)
	}
	return done("plan set for " + in.Provider)
}

// removePlan forgets a provider's billing plan.
func (s *Server) removePlan(_ context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, setupOut, error) {
	if err := s.setup.RemovePlan(in.ID); err != nil {
		return failErr[setupOut](err)
	}
	return done("removed the plan of " + in.ID)
}
