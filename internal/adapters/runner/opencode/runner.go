// Package opencode implements the core runner port on top of the opencode
// harness, with aurora-dispatch's worker rules on top of the harness's own
// prompt. See docs/adr/0002-opencode-integration.md and
// docs/adr/0030-worker-rules-on-top-of-the-harness-prompt.md.
package opencode

import (
	"cmp"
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
	stall    time.Duration
	creds    Credentials
	// backups is nil when no state directory was configured.
	backups *configbackup.Store
	// stateDir holds the worker rules file; empty means the run directory.
	stateDir string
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
	// StallTimeout stops a run that prints nothing for that long; zero
	// disables it.
	StallTimeout time.Duration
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
	DefaultTimeout = core.DefaultTimeLimit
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
	r := &Runner{bin: cfg.Binary, agent: cfg.Agent, logger: logger, installs: newWorkspaceInstalls(), maxSteps: cfg.MaxSteps, timeout: cfg.Timeout, stall: cfg.StallTimeout, creds: cfg.Credentials, stateDir: cfg.StateDir}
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
	// stall is the detail of a run stopped for printing nothing, or "".
	stall string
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
	limit := cmp.Or(spec.TimeLimit, r.timeout)
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	watchCtx, watchdog := proc.Watch(runCtx, r.stall)
	defer watchdog.Stop()
	result := r.execute(watchCtx, spec, lease, watchdog)
	outcome := result.stream.outcome()
	outcome.Duration = time.Since(started)
	if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		outcome.Status, outcome.Detail = core.OutcomeTimedOut, fmt.Sprintf("worker stopped: time limit of %s reached", limit)
		return outcome, nil
	}
	if watchdog.Stalled() {
		result.stall = watchdog.Detail()
	}
	final, err := r.classify(ctx, spec, outcome, result)
	r.markKeyLimit(lease, &final)
	return final, err
}

// execute runs the command with the prompt on stdin and pumps the event
// stream until the process ends.
func (r *Runner) execute(ctx context.Context, spec core.RunnerSpec, lease Lease, watchdog *proc.Watchdog) runResult {
	cmd := r.command(ctx, spec, lease)
	var stderr tailBuffer
	cmd.Stderr = &stderr
	s := newStream(nil, spec.Model, spec.Workspace)
	s.skipped = func(size int) {
		r.logger.Warn("opencode event line too long; skipped", "task", spec.TaskID, "bytes", size)
	}
	waitErr := proc.Run(cmd, spec.Prompt, func(r io.Reader) error {
		s.reader = watchdog.Reader(r)
		return s.pump()
	})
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
	case result.stall != "":
		r.logger.Info("opencode run stalled", "task", spec.TaskID, "detail", result.stall)
		outcome = failed(outcome, result.stall)
		outcome.Stalled = true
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
	outcome = failed(outcome, truncate(detail, 2000))
	outcome.Transient = result.stream != nil && result.stream.transient()
	return outcome, nil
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
