package claudecode

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// capObserver blocks the provider once the weekly usage reaches 35%.
type capObserver struct{ seen []float64 }

func (o *capObserver) Observe(_ string, _, weekly float64) string {
	o.seen = append(o.seen, weekly)
	if weekly >= 35 {
		return "weekly usage reached the 35% cap"
	}
	return ""
}

// fakeBinary builds the fake claude CLI and returns its path.
func fakeBinary(t *testing.T) string {
	t.Helper()
	name := "claude"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	build := exec.Command("go", "build", "-o", out, "./testdata/fakeclaude")
	if msg, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake claude: %v\n%s", err, msg)
	}
	return out
}

func run(t *testing.T, mode string, obs UsageObserver) core.Outcome {
	t.Helper()
	t.Setenv("FAKE_MODE", mode)
	ws := t.TempDir()
	r := New(Config{Binary: fakeBinary(t), Accounts: map[string]string{"claude-friend": ""}, Observer: obs, Timeout: 30 * time.Second}, nil)
	out, err := r.Run(context.Background(), core.RunnerSpec{
		TaskID: "t1", Model: "claude-friend/claude-sonnet-5-5", Workspace: ws, Prompt: "do it",
		CheckpointPath: filepath.Join(t.TempDir(), "cp.json"), RunDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// npm installs claude as a .cmd on Windows, which cuts an argument at the
// first line break and drops the ones after it.
func TestInstructionsAndFlagsSurviveACmdShim(t *testing.T) {
	bin := fakeBinary(t)
	if runtime.GOOS == "windows" {
		shim := filepath.Join(t.TempDir(), "claude.cmd")
		if err := os.WriteFile(shim, []byte("@\""+bin+"\" %*\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		bin = shim
	}
	t.Setenv("FAKE_MODE", "args")
	r := New(Config{Binary: bin, Accounts: map[string]string{"c": ""}, Timeout: 30 * time.Second}, nil)
	out, err := r.Run(context.Background(), core.RunnerSpec{
		TaskID: "t1", Model: "c/m", Workspace: t.TempDir(), RunDir: t.TempDir(), Prompt: "do it",
	})
	if err != nil {
		t.Fatal(err)
	}
	prompt, flags, _ := strings.Cut(out.Summary, "|")
	if prompt != fmt.Sprint(len(core.WorkerInstructions)) {
		t.Errorf("instructions arrived with %s bytes, want %d (%s)", prompt, len(core.WorkerInstructions), out.Detail)
	}
	for _, flag := range []string{"--permission-mode bypassPermissions", "--strict-mcp-config", "--disable-slash-commands"} {
		if !strings.Contains(flags, flag) {
			t.Errorf("flag %s is missing from %s", flag, flags)
		}
	}
}

func TestRunParsesFilesUsageAndSummary(t *testing.T) {
	obs := &capObserver{}
	out := run(t, "ok", obs)
	if out.Status != core.OutcomeCompleted || out.Summary != "wrote the file" {
		t.Fatalf("outcome = %s %q (%s)", out.Status, out.Summary, out.Detail)
	}
	if len(out.FilesChanged) != 1 || out.FilesChanged[0].Path != "out.txt" || out.FilesChanged[0].Change != "added" {
		t.Errorf("files = %+v", out.FilesChanged)
	}
	if len(out.Documents) != 1 || out.Documents[0].Content != "hello" {
		t.Errorf("documents = %+v", out.Documents)
	}
	u := out.Usage
	if u.InputTokens != 10 || u.OutputTokens != 4 || u.CacheReadTokens != 7 || u.CacheWriteTokens != 5 || u.Steps != 2 {
		t.Errorf("usage = %+v", u)
	}
	if len(obs.seen) != 1 || obs.seen[0] < 9.9 || obs.seen[0] > 10.1 {
		t.Errorf("observer saw %v, want one 10%% reading", obs.seen)
	}
}

func TestRunStopsWhenHardCapIsReached(t *testing.T) {
	start := time.Now()
	out := run(t, "cap", &capObserver{})
	if out.Status != core.OutcomeLimitHit || !strings.Contains(out.Detail, "35% cap") {
		t.Fatalf("outcome = %s: %s", out.Status, out.Detail)
	}
	if out.RetrySameModel {
		t.Error("a hard cap must hand the task to another model")
	}
	if time.Since(start) > 25*time.Second {
		t.Error("the worker was not stopped when the cap was reached")
	}
}

func TestRunClassifiesAUsageLimitAsLimitHit(t *testing.T) {
	out := run(t, "limit", nil)
	if out.Status != core.OutcomeLimitHit || !out.LimitSeen {
		t.Errorf("outcome = %s (%s), want limit_hit", out.Status, out.Detail)
	}
}

func TestHandlesOnlyConfiguredAccounts(t *testing.T) {
	r := New(Config{Accounts: map[string]string{"claude-friend": ""}}, nil)
	if !r.Handles("claude-friend/claude-sonnet-5-5") || r.Handles("opencode/big-pickle") {
		t.Error("Handles must match the configured provider ids only")
	}
	if _, err := os.Stat("."); err != nil {
		t.Fatal(err)
	}
}
