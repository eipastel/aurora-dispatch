// Package claudecode implements the core runner port on top of the Claude
// Code CLI, so a Claude subscription account can work as a worker. Each
// provider id maps to one account through its CLAUDE_CONFIG_DIR; the login
// stays inside the CLI and this package never opens it.
package claudecode

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/proc"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/transient"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

// DefaultTimeout caps one worker run so a runaway task cannot burn quota.
const DefaultTimeout = core.DefaultTimeLimit

// Config configures the runner.
type Config struct {
	// Binary is the claude executable, default "claude".
	Binary string
	// Accounts maps a provider id to the CLAUDE_CONFIG_DIR of its account;
	// an empty directory means the default login.
	Accounts map[string]string
	// Timeout caps one run, default DefaultTimeout.
	Timeout time.Duration
	// StallTimeout stops a run that prints nothing for that long; zero
	// disables it.
	StallTimeout time.Duration
	// Observer receives the account usage reported during a run.
	Observer UsageObserver
}

// Runner starts one Claude Code worker per execution.
type Runner struct {
	cfg    Config
	logger *slog.Logger
	mu     sync.RWMutex
}

// New returns a runner.
func New(cfg Config, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Binary == "" {
		cfg.Binary = "claude"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	return &Runner{cfg: cfg, logger: logger}
}

// Handles reports whether the provider of a model id is a Claude account.
func (r *Runner) Handles(model string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.cfg.Accounts[providerOf(model)]
	return ok
}

// SetAccounts replaces the claude accounts while the server runs.
func (r *Runner) SetAccounts(accounts map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg.Accounts = accounts
}

// configDir returns the config directory of a provider's account.
func (r *Runner) configDir(provider string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cfg.Accounts[provider]
}

// providerOf returns the provider part of a <provider>/<model> id.
func providerOf(model string) string {
	provider, _, _ := strings.Cut(model, "/")
	return provider
}

// modelOf returns the model part of a <provider>/<model> id.
func modelOf(model string) string {
	_, name, _ := strings.Cut(model, "/")
	return name
}

// Run performs one worker execution.
func (r *Runner) Run(ctx context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	started := time.Now()
	provider := providerOf(spec.Model)
	limit := cmp.Or(spec.TimeLimit, r.cfg.Timeout)
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	s := newStream(provider, spec.Workspace, r.cfg.Observer, cancel)
	watchCtx, watchdog := proc.Watch(runCtx, r.cfg.StallTimeout)
	defer watchdog.Stop()
	stderr, waitErr := r.execute(watchCtx, spec, s, watchdog)
	outcome := s.outcome(spec.Model)
	outcome.Duration = time.Since(started)

	switch {
	case ctx.Err() != nil:
		outcome.Status, outcome.Detail = core.OutcomeFailed, "worker stopped: task cancelled"
	case outcome.Status == core.OutcomeLimitHit:
		// The stream already named the limit or the cap.
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		outcome.Status, outcome.Detail = core.OutcomeTimedOut, fmt.Sprintf("worker stopped: time limit of %s reached", limit)
	case waitErr != nil && watchdog.Stalled():
		outcome.Status, outcome.Detail, outcome.Stalled = core.OutcomeFailed, watchdog.Detail(), true
	case waitErr != nil && outcome.Status == core.OutcomeCompleted:
		outcome.Status = core.OutcomeFailed
		outcome.Detail = firstNonEmpty(stderr, waitErr.Error())
		if isLimitText(outcome.Detail) {
			outcome.Status, outcome.LimitSeen = core.OutcomeLimitHit, true
		}
	}
	if outcome.Status == core.OutcomeFailed && outcome.Detail == "" {
		outcome.Detail = "claude exited without a result"
	}
	// A worker that reported success is not run again, however it exited.
	if outcome.Status == core.OutcomeFailed && ctx.Err() == nil && !outcome.Stalled && (s.isError || s.summary == "") {
		outcome.Transient = isTransient(outcome.Detail)
	}
	r.logger.Info("claude worker finished", "task", spec.TaskID, "provider", provider, "status", outcome.Status)
	return outcome, nil
}

// apiStatus is how the CLI writes the status of a failed API call.
var apiStatus = regexp.MustCompile(`API Error: (\d{3})\b`)

// isTransient reports whether an error text of the CLI names a provider or
// connection failure.
func isTransient(text string) bool {
	status := 0
	if m := apiStatus.FindStringSubmatch(text); m != nil {
		status, _ = strconv.Atoi(m[1]) // Three digits always convert.
	}
	return transient.Is(status, text)
}

// execute runs the command with the prompt on stdin and pumps its events.
func (r *Runner) execute(ctx context.Context, spec core.RunnerSpec, s *stream, watchdog *proc.Watchdog) (stderrTail string, err error) {
	// In a file, because the claude.cmd that npm installs on Windows cuts the
	// command line at the first line break, losing the later flags too.
	promptFile := filepath.Join(spec.RunDir, "worker-rules.md")
	if err := os.WriteFile(promptFile, []byte(core.WorkerInstructions), 0o600); err != nil {
		return "", fmt.Errorf("write worker instructions: %w", err)
	}
	cmd := r.command(ctx, spec, promptFile)
	var errBuf tail
	cmd.Stderr = &errBuf
	s.skipped = func(size int) {
		r.logger.Warn("claude event line too long; skipped", "task", spec.TaskID, "bytes", size)
	}
	err = proc.Run(cmd, spec.Prompt, func(out io.Reader) error {
		return s.pump(watchdog.Reader(out))
	})
	return errBuf.String(), err
}

// command builds the claude invocation for one run. The worker rules go on top
// of Claude Code's own system prompt, which knows how to write code with its
// tools (ADR-0030).
func (r *Runner) command(ctx context.Context, spec core.RunnerSpec, promptFile string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, r.cfg.Binary, "-p",
		"--output-format", "stream-json", "--verbose",
		"--no-session-persistence",
		"--model", modelOf(spec.Model),
		"--append-system-prompt-file", promptFile,
		"--permission-mode", "bypassPermissions",
		"--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands",
	)
	cmd.Dir = spec.Workspace
	cmd.Env = append(os.Environ(),
		core.WorkerTaskEnv+"="+spec.TaskID,
		"AURORA_WORKSPACE="+spec.Workspace,
		"AURORA_CHECKPOINT_PATH="+core.PortablePath(spec.CheckpointPath),
		// The default prompt would have the worker keep notes in the account.
		"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
	)
	if dir := r.configDir(providerOf(spec.Model)); dir != "" {
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+dir)
	}
	proc.Configure(cmd)
	return cmd
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// tail keeps the end of stderr for error reports.
type tail struct{ buf []byte }

// Write implements io.Writer, keeping the last 2000 bytes.
func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2000 {
		t.buf = t.buf[len(t.buf)-2000:]
	}
	return len(p), nil
}

// String returns the kept tail.
func (t *tail) String() string { return string(t.buf) }
