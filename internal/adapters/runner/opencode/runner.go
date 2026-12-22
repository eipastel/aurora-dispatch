// Package opencode implements the core runner port on top of the opencode
// harness, driven with aurora-dispatch's own instructions instead of the
// harness defaults. See docs/adr/0002-opencode-integration.md.
package opencode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/configbackup"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/proc"
	"github.com/eipastel/aurora-dispatch/internal/core"
)

// Runner starts one opencode worker per execution.
type Runner struct {
	bin      string
	agent    string
	logger   *slog.Logger
	installs *workspaceInstalls
	maxSteps int
	timeout  time.Duration
	creds    Credentials
	// backups is nil when no state directory was configured.
	backups *configbackup.Store
}

// Config configures the runner.
type Config struct {
	// Binary is the opencode executable; empty means "opencode" from PATH.
	Binary string
	// Agent is the agent name the runner defines in the workspace config.
	Agent string
	// MaxSteps caps the agent steps of one run; zero means DefaultMaxSteps.
	MaxSteps int
	// Timeout caps the wall-clock time of one run; zero means
	// DefaultTimeout.
	Timeout time.Duration
	// Credentials rotates provider keys across runs; nil means every run
	// uses the harness's own stored logins.
	Credentials Credentials
	// StateDir, outside any workspace, keeps the user's harness config on
	// disk while it is replaced, so a killed process cannot lose it. Empty
	// keeps it in memory only.
	StateDir string
}

// Defaults that keep a runaway task from burning quota for hours.
const (
	// DefaultMaxSteps is the step cap of one worker run.
	DefaultMaxSteps = 150
	// DefaultTimeout is the time cap of one worker run.
	DefaultTimeout = time.Hour
)

// New returns a runner.
func New(cfg Config, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Binary == "" {
		cfg.Binary = "opencode"
	}
	if cfg.Agent == "" {
		cfg.Agent = "aurora"
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = DefaultMaxSteps
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	r := &Runner{bin: cfg.Binary, agent: cfg.Agent, logger: logger, installs: newWorkspaceInstalls(), maxSteps: cfg.MaxSteps, timeout: cfg.Timeout, creds: cfg.Credentials}
	if cfg.StateDir != "" {
		r.backups = configbackup.New(cfg.StateDir, logger)
	}
	return r
}

// RestoreAbandoned puts back the config of every workspace whose tasks all
// ended without restoring it.
func (r *Runner) RestoreAbandoned(ctx context.Context) error {
	if r.backups == nil {
		return nil
	}
	return r.backups.RestoreAbandoned(ctx)
}

// runResult carries what one execution produced.
type runResult struct {
	stream     *stream
	stderrTail string
	waitErr    error
}

// Run performs one worker execution: it installs the per-run harness config
// in the workspace, starts opencode, streams its structured output and
// classifies the outcome.
func (r *Runner) Run(ctx context.Context, spec core.RunnerSpec) (out core.Outcome, err error) {
	started := time.Now()
	harness, err := newHarness(r, spec)
	if err != nil {
		return core.Outcome{Status: core.OutcomeFailed, Detail: err.Error()}, nil
	}
	defer func() {
		if note := harness.restore(); note != "" {
			out.Notes = append(out.Notes, note)
		}
	}()

	var lease Lease
	if r.creds != nil {
		var ok bool
		if lease, ok = r.creds.Acquire(providerOf(spec.Model)); !ok {
			return allKeysLimited(providerOf(spec.Model)), nil
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	result := r.execute(runCtx, spec, lease)
	outcome := result.stream.outcome()
	outcome.Duration = time.Since(started)
	if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return failed(outcome, fmt.Sprintf("worker stopped: time limit of %s reached", r.timeout)), nil
	}
	final, err := r.classify(ctx, spec, outcome, result)
	r.markKeyLimit(lease, &final)
	return final, err
}

// execute starts the command, feeds the prompt over stdin and pumps the
// event stream until the process ends.
func (r *Runner) execute(ctx context.Context, spec core.RunnerSpec, lease Lease) runResult {
	cmd := r.command(ctx, spec, lease)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return runResult{stream: newStream(nil, spec.Model, spec.Workspace), waitErr: err}
	}
	var stderr tailBuffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return runResult{stream: newStream(nil, spec.Model, spec.Workspace), waitErr: err}
	}
	if err := cmd.Start(); err != nil {
		return runResult{stream: newStream(nil, spec.Model, spec.Workspace), waitErr: fmt.Errorf("start opencode: %w", err)}
	}
	// Feed the prompt over stdin; the writer goroutine's owner waits below.
	promptDone := make(chan struct{})
	go func() {
		defer close(promptDone)
		_, _ = io.WriteString(stdin, spec.Prompt)
		_ = stdin.Close()
	}()
	s := newStream(stdout, spec.Model, spec.Workspace)
	s.skipped = func(size int) {
		r.logger.Warn("opencode event line too long; skipped", "task", spec.TaskID, "bytes", size)
	}
	if err := s.pump(); err != nil {
		r.logger.Warn("opencode output read failed", "task", spec.TaskID, "error", err)
	}
	waitErr := cmd.Wait()
	<-promptDone
	return runResult{stream: s, stderrTail: stderr.String(), waitErr: waitErr}
}

// classify turns the process result and the stream state into an outcome.
func (r *Runner) classify(ctx context.Context, spec core.RunnerSpec, outcome core.Outcome, result runResult) (core.Outcome, error) {
	switch {
	case result.waitErr == nil:
		// The harness finished; internal retries (including rate limits it
		// recovered from) do not make the task a handoff case.
		return outcome, nil
	case ctx.Err() != nil:
		return failed(outcome, "worker stopped: task cancelled"), nil
	case outcome.LimitSeen:
		outcome.Status = core.OutcomeLimitHit
		outcome.Detail = truncate(firstNonEmpty(outcome.Detail, result.stderrTail), 2000)
		return outcome, nil
	default:
		return r.failedOutcome(spec, outcome, result)
	}
}

// failedOutcome builds the failed outcome with the most informative detail.
func (r *Runner) failedOutcome(spec core.RunnerSpec, outcome core.Outcome, result runResult) (core.Outcome, error) {
	detail := firstNonEmpty(outcome.Detail, result.stderrTail)
	if detail == "" && result.waitErr != nil {
		detail = fmt.Sprintf("opencode ended with %v and reported no reason (no error event, nothing on stderr)", result.waitErr)
	}
	if detail == "" {
		detail = "opencode exited without a result"
	}
	r.logger.Info("opencode run failed", "task", spec.TaskID, "detail", truncate(detail, 500))
	return failed(outcome, truncate(detail, 2000)), nil
}

// failed marks an execution as failed and keeps what the worker did until
// then: its files stay in the workspace, so the supervisor must see them.
func failed(outcome core.Outcome, detail string) core.Outcome {
	outcome.Status, outcome.Detail = core.OutcomeFailed, detail
	return outcome
}

// command builds the opencode invocation with the runner's environment. The
// prompt goes over stdin: opencode.exe (a Bun binary) truncates a multiline
// argv element at the first newline, while stdin preserves it (verified in
// docs/adr/0002-opencode-integration.md).
func (r *Runner) command(ctx context.Context, spec core.RunnerSpec, lease Lease) *exec.Cmd {
	cmd := exec.CommandContext(ctx, r.bin,
		"run", "--standalone",
		"--agent", r.agent,
		"--model", spec.Model,
		"--auto",
		"--format", "json",
		"--archived",
		"--title", spec.TaskID,
	)
	cmd.Dir = spec.Workspace
	proc.Configure(cmd)
	cmd.Env = append(os.Environ(),
		"OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1",
		core.WorkerTaskEnv+"="+spec.TaskID,
		"AURORA_WORKSPACE="+spec.Workspace,
		"AURORA_CHECKPOINT_PATH="+core.PortablePath(spec.CheckpointPath),
	)
	if lease != nil {
		cmd.Env = append(cmd.Env, lease.Env()...)
	}
	return cmd
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
