package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

func TestHarnessInstallAndRestore(t *testing.T) {
	ws := t.TempDir()
	runDir := t.TempDir()
	r := New(Config{}, nil)
	spec := core.RunnerSpec{Workspace: ws, RunDir: runDir}

	// No pre-existing config: the harness writes one at the workspace root
	// and removes it on restore.
	h, err := newHarness(r, spec)
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	path := filepath.Join(ws, "opencode.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config not written: %v", err)
	}
	data, _ := os.ReadFile(path)
	var cfg struct {
		Instructions []string                  `json:"instructions"`
		Agents       map[string]map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil || len(cfg.Instructions) != 1 {
		t.Fatalf("instructions = %v, %v; want the worker rules file", cfg.Instructions, err)
	}
	if rules, err := os.ReadFile(cfg.Instructions[0]); err != nil || string(rules) != core.WorkerInstructions {
		t.Errorf("worker rules file: %v, %d bytes", err, len(rules))
	}
	if _, replaced := cfg.Agents["aurora"]["system"]; replaced {
		t.Error("the agent must keep the harness's own system prompt")
	}
	h.restore()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("config should be removed on restore")
	}
}

func TestHarnessParksDotOpenCodeConfig(t *testing.T) {
	ws := t.TempDir()
	runDir := t.TempDir()
	dot := filepath.Join(ws, ".opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(dot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dot, []byte(`{"project": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New(Config{}, nil)
	h, err := newHarness(r, core.RunnerSpec{Workspace: ws, RunDir: runDir})
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	// While installed, the .opencode config is gone and ours is present.
	if _, err := os.Stat(dot); !os.IsNotExist(err) {
		t.Error(".opencode config should be parked during the run")
	}
	h.restore()
	data, err := os.ReadFile(dot)
	if err != nil || string(data) != `{"project": true}` {
		t.Errorf(".opencode config not restored: %v, %s", err, data)
	}
}

func TestHarnessRestoresBackup(t *testing.T) {
	ws := t.TempDir()
	runDir := t.TempDir()
	dir := filepath.Join(ws, ".opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(original, []byte(`{"keep": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New(Config{}, nil)
	h, err := newHarness(r, core.RunnerSpec{Workspace: ws, RunDir: runDir})
	if err != nil {
		t.Fatalf("newHarness: %v", err)
	}
	// Our config replaced the original.
	data, _ := os.ReadFile(original)
	if strings.Contains(string(data), "keep") {
		t.Error("harness config should have replaced the original")
	}
	h.restore()
	data, _ = os.ReadFile(original)
	if string(data) != `{"keep": true}` {
		t.Errorf("original not restored: %s", data)
	}
}

func TestStreamParsesEvents(t *testing.T) {
	events := "" +
		`{"type":"step_start","sessionID":"ses_1"}` + "\n" +
		`{"type":"retry","attempt":2,"error":{"type":"provider.rate-limit","message":"overloaded","status":429}}` + "\n" +
		`{"type":"text","part":{"type":"text","text":"created the file"}}` + "\n" +
		`{"type":"step_finish","part":{"type":"step-finish","tokens":{"input":120,"output":40,"reasoning":60,"cache":{"read":5,"write":6}},"cost":0.0008}}` + "\n"
	s := newStream(strings.NewReader(events), "zai/glm-4.7-flash", `C:\ws`)
	if err := s.pump(); err != nil {
		t.Fatalf("pump: %v", err)
	}
	out := s.outcome()
	if out.Summary != "created the file" {
		t.Errorf("summary = %q", out.Summary)
	}
	if !out.LimitSeen {
		t.Error("limit signal not detected")
	}
	if out.Usage.InputTokens != 120 || out.Usage.OutputTokens != 40 || out.Usage.ReasoningTokens != 60 {
		t.Errorf("token usage = %+v", out.Usage)
	}
	if out.Usage.CacheReadTokens != 5 || out.Usage.CacheWriteTokens != 6 {
		t.Errorf("cache usage = %+v", out.Usage)
	}
	if out.Usage.Steps != 1 {
		t.Errorf("steps = %d, want 1", out.Usage.Steps)
	}
	if out.Usage.CostUSD < 0.0007 || out.Usage.CostUSD > 0.0009 {
		t.Errorf("cost = %v", out.Usage.CostUSD)
	}
}

// A final error event (the free tier running out ends the run with exit 1 and
// nothing on stderr) is a limit the router can hand off, and any other error
// event explains the failure instead of leaving a bare exit status.
func TestStreamFinalErrorEvent(t *testing.T) {
	limit := `{"type":"error","error":{"type":"provider.free-limit","message":"Free usage limit reached.","status":429}}` + "\n"
	s := newStream(strings.NewReader(limit), "opencode/big-pickle", "/ws")
	_ = s.pump()
	out := s.outcome()
	if !out.LimitSeen || !strings.Contains(out.Detail, "Free usage limit reached") {
		t.Errorf("limit outcome = %+v", out)
	}
	other := `{"type":"error","error":{"type":"provider.error","message":"model not found","status":404}}` + "\n"
	s = newStream(strings.NewReader(other), "x/y", "/ws")
	_ = s.pump()
	out = s.outcome()
	if out.LimitSeen || !strings.Contains(out.Detail, "model not found") {
		t.Errorf("failure outcome = %+v", out)
	}
}

// TestStreamDerivesFileChanges parses real tool event shapes: write carries
// the created content, edit carries the replaced strings (ADR-0009).
func TestStreamDerivesFileChanges(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "sub")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(filepath.Join(workspace, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	file := string(quoted)
	events := "" +
		`{"type":"tool_use","part":{"type":"tool","tool":"write","state":{"status":"completed","input":{"path":` + file + `,"content":"hello"},"output":"Created file successfully: hello.txt"}}}` + "\n" +
		`{"type":"tool_use","part":{"type":"tool","tool":"edit","state":{"status":"completed","input":{"path":` + file + `,"oldString":"hello","newString":"hello world"},"output":"Edited file"}}}` + "\n" +
		`{"type":"tool_use","part":{"type":"tool","tool":"shell","state":{"status":"completed","input":{"command":"pwd"},"output":"ok"}}}` + "\n" +
		`{"type":"step_finish","part":{"type":"step-finish","tokens":{"input":10,"output":3,"reasoning":0,"cache":{"read":0,"write":0}},"cost":0.001}}` + "\n"
	s := newStream(strings.NewReader(events), "a/b", root)
	if err := s.pump(); err != nil {
		t.Fatalf("pump: %v", err)
	}
	out := s.outcome()
	// The shell event must be ignored; write then edit collapse to one
	// modified hello.txt.
	if len(out.FilesChanged) != 1 || out.FilesChanged[0].Path != "sub/hello.txt" {
		t.Fatalf("files changed = %+v", out.FilesChanged)
	}
	if out.FilesChanged[0].Change != "modified" {
		t.Errorf("last change = %s, want modified", out.FilesChanged[0].Change)
	}
	if !strings.Contains(out.Diff, "+hello world") {
		t.Errorf("diff = %q", out.Diff)
	}
	if out.Usage.CostUSD != 0.001 || out.Usage.Steps != 1 {
		t.Errorf("usage = %+v", out.Usage)
	}
	// The content of the write is outdated by the edit.
	if len(out.Documents) != 0 {
		t.Errorf("documents = %+v, want none", out.Documents)
	}
}

func TestStreamToleratesNoise(t *testing.T) {
	events := "not json at all\n" +
		`{"type":"text","part":{"type":"text","text":"ok"}}` + "\n" +
		"\n" +
		`{"type":"step_finish","part":{"type":"step-finish","tokens":{"input":5,"output":6}}}` + "\n"
	s := newStream(strings.NewReader(events), "a/b", `C:\ws`)
	if err := s.pump(); err != nil {
		t.Fatalf("pump: %v", err)
	}
	out := s.outcome()
	if out.Summary != "ok" || out.LimitSeen {
		t.Errorf("outcome = %+v", out)
	}
	if out.Usage.InputTokens != 5 || out.Usage.OutputTokens != 6 {
		t.Errorf("usage = %+v", out.Usage)
	}
}

func TestIsLimitSignal(t *testing.T) {
	positive := []struct {
		typ string
		st  int
		msg string
	}{
		{"provider.rate-limit", 429, "overloaded"},
		{"provider.error", 429, ""},
		{"provider.error", 500, "Rate limit reached for requests"},
		{"provider.error", 500, "The service may be temporarily overloaded"},
		{"provider.error", 0, "quota exceeded for this model"},
		{"provider.error", 0, "Daily request limit exceeded"},
		{"provider.error", 0, "error code: 1305"},
	}
	for _, tt := range positive {
		if !isLimitSignal(tt.typ, tt.st, tt.msg) {
			t.Errorf("isLimitSignal(%q, %d, %q) = false, want true", tt.typ, tt.st, tt.msg)
		}
	}
	negative := []struct {
		typ string
		st  int
		msg string
	}{
		{"provider.error", 500, "internal server error"},
		{"network", 0, "connection refused"},
		{"context_length_exceeded", 400, "maximum context length exceeded"},
		{"provider.error", 400, "context window limit exceeded: 213050 tokens"},
		{"provider.error", 0, "deadline exceeded"},
		{"provider.error", 0, "request 91305x failed"},
	}
	for _, tt := range negative {
		if isLimitSignal(tt.typ, tt.st, tt.msg) {
			t.Errorf("isLimitSignal(%q, %d, %q) = true, want false", tt.typ, tt.st, tt.msg)
		}
	}
}

func TestHarnessSharedByParallelTasks(t *testing.T) {
	ws := t.TempDir()
	path := filepath.Join(ws, "opencode.json")
	if err := os.WriteFile(path, []byte(`{"mine": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := New(Config{}, nil)
	spec := core.RunnerSpec{Workspace: ws, RunDir: t.TempDir()}
	a, err := newHarness(r, spec)
	if err != nil {
		t.Fatalf("newHarness a: %v", err)
	}
	b, err := newHarness(r, spec)
	if err != nil {
		t.Fatalf("newHarness b: %v", err)
	}
	// The first task finishing must not remove the config the second needs.
	a.restore()
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "worker-rules-") {
		t.Fatal("config removed while another task still runs")
	}
	// The last task out restores the user's original file exactly.
	b.restore()
	data, _ = os.ReadFile(path)
	if string(data) != `{"mine": true}` {
		t.Errorf("original not restored: %s", data)
	}
}

func TestHarnessLeavesNoTraceAfterParallelTasks(t *testing.T) {
	ws := t.TempDir()
	r := New(Config{}, nil)
	spec := core.RunnerSpec{Workspace: ws, RunDir: t.TempDir()}
	a, _ := newHarness(r, spec)
	b, _ := newHarness(r, spec)
	c, _ := newHarness(r, spec)
	b.restore()
	a.restore()
	c.restore()
	entries, _ := os.ReadDir(ws)
	if len(entries) != 0 {
		t.Errorf("workspace not clean: %v", entries)
	}
}

func TestConfigJSONCapsContextGrowth(t *testing.T) {
	r := New(Config{MaxSteps: 42}, nil)
	data, err := r.configJSON(core.RunnerSpec{RunDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		ToolOutput struct {
			MaxLines int `json:"max_lines"`
			MaxBytes int `json:"max_bytes"`
		} `json:"tool_output"`
		Agents map[string]struct {
			Steps int `json:"steps"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.ToolOutput.MaxLines != toolOutputMaxLines || cfg.ToolOutput.MaxBytes != toolOutputMaxBytes {
		t.Errorf("tool_output = %+v", cfg.ToolOutput)
	}
	if got := cfg.Agents["aurora"].Steps; got != 42 {
		t.Errorf("steps = %d, want 42", got)
	}
	if def := New(Config{}, nil); def.maxSteps != DefaultMaxSteps || def.timeout != DefaultTimeout {
		t.Errorf("defaults = %d, %s", def.maxSteps, def.timeout)
	}
}

// The ChatGPT subscription running out is an account limit: the real error
// the opencode CLI printed, with HTTP status 200.
func TestStreamAccountLimit(t *testing.T) {
	ev := `{"type":"error","error":{"type":"provider.chatgpt-limit","message":"ChatGPT usage limit reached. Check ChatGPT Settings.","status":200}}` + "\n"
	s := newStream(strings.NewReader(ev), "openai/gpt-6-sol", "/ws")
	_ = s.pump()
	out := s.outcome()
	if !out.LimitSeen || !out.AccountLimit {
		t.Errorf("outcome = %+v", out)
	}
	free := `{"type":"error","error":{"type":"provider.free-limit","message":"Free usage limit reached.","status":429}}` + "\n"
	s = newStream(strings.NewReader(free), "opencode/big-pickle", "/ws")
	_ = s.pump()
	if out := s.outcome(); !out.LimitSeen || out.AccountLimit {
		t.Errorf("a free-tier limit is per model, outcome = %+v", out)
	}
}
