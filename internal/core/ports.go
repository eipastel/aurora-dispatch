// Package core holds the aurora-dispatch engine: the use cases that accept
// tasks, route them to models, run workers and hand work between models.
// Everything that touches the outside world is a port defined here and
// implemented by an adapter.
package core

import (
	"context"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Provider reports the models of one AI service and their quota. Adapters
// implement it per service; the actual model calls are made by the runner's
// harness, not by aurora-dispatch.
type Provider interface {
	// Models reports the models this provider offers and their status. It
	// may wait for that status to be checked: routing relies on it.
	Models(ctx context.Context) ([]routing.ModelInfo, error)
	// LastKnownModels is Models for listings: it answers at once with what
	// is already known, and a status never checked is ModelChecking.
	LastKnownModels(ctx context.Context) ([]routing.ModelInfo, error)
}

// WorkerTaskEnv is the environment variable that carries the task id into a
// worker. Every runner sets it, and a server started with it refuses to run.
const WorkerTaskEnv = "AURORA_TASK_ID"

// RunnerSpec describes one worker execution.
type RunnerSpec struct {
	// TaskID identifies the task the worker runs.
	TaskID string
	// Model is the model the worker must use, <provider>/<model>.
	Model string
	// Workspace is the absolute directory the worker acts on.
	Workspace string
	// RunDir is the task's runtime directory, outside the workspace.
	RunDir string
	// CheckpointPath is where the worker writes its checkpoint file.
	CheckpointPath string
	// Prompt is the full instruction text for the worker.
	Prompt string
	// Deliverables lists the paths, relative to the workspace, where the
	// requested output must be written.
	Deliverables []string
	// TimeLimit caps this run; zero means the runner's own default.
	TimeLimit time.Duration
}

// OutcomeStatus says how a worker execution ended.
type OutcomeStatus string

// The outcome statuses.
const (
	// OutcomeCompleted means the worker finished the task.
	OutcomeCompleted OutcomeStatus = "completed"
	// OutcomeLimitHit means the model hit its quota mid-task.
	OutcomeLimitHit OutcomeStatus = "limit_hit"
	// OutcomeFailed means the worker ended in error.
	OutcomeFailed OutcomeStatus = "failed"
	// OutcomeTimedOut means the worker was stopped at its time limit. The
	// work done so far can be continued.
	OutcomeTimedOut OutcomeStatus = "timed_out"
)

// Outcome is the result of one worker execution.
type Outcome struct {
	// Status says how the execution ended.
	Status OutcomeStatus
	// Summary is the worker's final message.
	Summary string
	// Detail carries error information when the execution failed.
	Detail string
	// Transient says that a failed execution failed because of the provider or
	// the connection, not the task, so another attempt may work. Only set
	// with OutcomeFailed.
	Transient bool
	// Stalled says that the runner stopped the worker because it printed
	// nothing for too long. Only set with OutcomeFailed, and never together
	// with Transient.
	Stalled bool
	// Notes are what the runner itself has to tell the supervisor, whatever
	// the outcome.
	Notes []string
	// FilesChanged lists the files the worker changed, as reported by the
	// harness tool events. Best effort: see docs/mcp-tools.md.
	FilesChanged []task.FileChange
	// Diff collects per-file diffs the harness exposed, best effort.
	Diff string
	// Documents lists the deliverable contents the harness exposed.
	Documents []task.Document
	// Usage reports what the worker consumed.
	Usage task.Usage
	// Duration is the wall time of the execution.
	Duration time.Duration
	// LimitSeen reports whether the execution observed a quota signal; the
	// runner uses it to classify a failed exit as a limit hit.
	LimitSeen bool
	// RetrySameModel tells the engine that the limit hit only one key of the
	// model's provider and another key can continue the task on the same
	// model, so the model is not excluded from the next attempt.
	RetrySameModel bool
	// AccountLimit tells the engine that the limit belongs to the whole
	// account (a subscription), not to one model: every model of the same
	// provider rests, for the account limit cooldown.
	AccountLimit bool
}

// Runner starts and controls one worker execution. Implementations must
// honor ctx cancellation by stopping the worker and must leave no files in
// the workspace except the requested output.
type Runner interface {
	// Run blocks until the worker ends or ctx is cancelled.
	Run(ctx context.Context, spec RunnerSpec) (Outcome, error)
}

// Store persists task state, checkpoints, result bundles and the usage
// ledger.
type Store interface {
	SharedState
	// PutTask creates or replaces the task record.
	PutTask(ctx context.Context, t task.Task) error
	// Task returns one task by id.
	Task(ctx context.Context, id string) (task.Task, error)
	// Tasks returns all tasks, optionally filtered by state.
	Tasks(ctx context.Context, state task.State) ([]task.Task, error)
	// RecentTasks returns the last limit submitted tasks, newest first,
	// optionally filtered by state, and how many match the filter.
	RecentTasks(ctx context.Context, state task.State, limit int) ([]task.Task, int, error)
	// PutCheckpoint records a checkpoint for the task.
	PutCheckpoint(ctx context.Context, taskID string, cp task.Checkpoint) error
	// LatestCheckpoint returns the most recent checkpoint, if any.
	LatestCheckpoint(ctx context.Context, taskID string) (task.Checkpoint, bool, error)
	// PutResult stores the result bundle with its retention deadline.
	PutResult(ctx context.Context, taskID string, bundle task.ResultBundle, retainUntil time.Time) error
	// Result returns the stored bundle, false when absent or expired.
	Result(ctx context.Context, taskID string) (task.ResultBundle, bool, error)
	// AddUsage appends one usage entry to the append-only ledger.
	AddUsage(ctx context.Context, taskID string, u task.Usage, at time.Time) error
	// TaskUsage returns every recorded usage entry of one task.
	TaskUsage(ctx context.Context, taskID string) ([]task.Usage, error)
	// UsageTotals aggregates the ledger, filtered and grouped. Nil bounds
	// mean unbounded.
	UsageTotals(ctx context.Context, from, to *time.Time, model string) (UsageTotals, error)
	// PurgeExpired deletes the result bundles whose retention ended before
	// now, the checkpoints, queue entries and cancel requests of finished
	// tasks, and the rests that ended. An interrupted task keeps its
	// checkpoints as long as its result.
	PurgeExpired(ctx context.Context, now time.Time) error
	// Close releases the store resources.
	Close() error
}

// UsageTotals is the aggregated usage ledger.
type UsageTotals struct {
	// ByModel groups the totals by model id.
	ByModel []task.Usage
	// ByDay groups the totals by the day the usage was recorded, dates in
	// YYYY-MM-DD (UTC).
	ByDay []DayUsage
}

// DayUsage is one day's aggregated usage.
type DayUsage struct {
	// Date is the day in YYYY-MM-DD (UTC).
	Date string
	// Usage holds the aggregated totals of that day.
	Usage task.Usage
}

// HistoryRecord is the fixed-format summary written to the task history
// after a task reaches a final state.
type HistoryRecord struct {
	// TaskID identifies the task.
	TaskID string
	// Title is the task label, may be empty.
	Title string
	// Workspace is the workspace the task ran in.
	Workspace string
	// State is the final state.
	State task.State
	// CreatedAt and UpdatedAt bound the task's life.
	CreatedAt, UpdatedAt time.Time
	// Models lists every model that worked on the task, in order.
	Models []string
	// DurationSeconds is the total wall time of the worker attempts.
	DurationSeconds float64
	// InputTokens and OutputTokens are the summed token totals.
	InputTokens, OutputTokens int64
	// CostUSD is the summed cost the harness reported.
	CostUSD float64
	// ChangedFiles counts the files the worker reported changing.
	ChangedFiles int
	// HandoffCount counts the model changes.
	HandoffCount int
	// Summary is a one-sentence summary of at most 200 characters.
	Summary string
}

// HistoryRecorder appends the standardized history of finished tasks
// outside any workspace.
type HistoryRecorder interface {
	// Record appends one finished task to the history.
	Record(ctx context.Context, r HistoryRecord) error
}

// Scratch owns the runtime directories of tasks, outside any workspace.
type Scratch interface {
	// Prepare creates the run directory for a task and returns its path.
	Prepare(taskID string) (string, error)
	// Cleanup removes the run directory of a task, on every exit path.
	Cleanup(taskID string) error
	// ReadCheckpoint returns the newest checkpoint the worker wrote in the
	// task's run directory, if any.
	ReadCheckpoint(taskID string) (task.Checkpoint, bool, error)
	// Beat changes the heartbeat of an existing run directory. It never
	// creates the directory.
	Beat(taskID string) error
	// Runs lists every run directory, of every server process.
	Runs() ([]RunInfo, error)
}

// RunInfo describes one run directory.
type RunInfo struct {
	// TaskID is the task that owns the directory.
	TaskID string
	// Heartbeat is the last value the owner wrote, empty when none.
	Heartbeat string
	// ModTime is when the directory or a file in it last changed.
	ModTime time.Time
}
