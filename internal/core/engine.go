package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Engine implements the aurora-dispatch use cases on top of the ports. It owns
// one goroutine per running task and holds no global state.
type Engine struct {
	cfg       Config
	store     Store
	scratch   Scratch
	runner    Runner
	estimator routing.Estimator
	history   HistoryRecorder
	tracker   ChangeTracker
	projects  ProjectReader
	cat       *catalog
	logger    *slog.Logger
	now       func() time.Time

	mu      sync.Mutex
	live    map[string]*liveTask
	idSeq   int
	idStamp string
	// idNonce tells apart the ids of server processes sharing one store.
	idNonce string

	// runsMu keeps heartbeats and run directory removal from overlapping.
	runsMu   sync.Mutex
	beatStop chan struct{}
	beatDone chan struct{}
	stopBeat sync.Once

	maintMu  sync.Mutex
	observed map[string]observation
}

// liveTask carries the runtime handles of one submitted task.
type liveTask struct {
	// cancel stops the task; errServerStopped as the cause interrupts it.
	cancel context.CancelCauseFunc
	resume chan struct{}
	done   chan struct{}
}

// EngineOption customizes an Engine at construction.
type EngineOption func(*Engine)

// WithClock replaces the clock, for tests.
func WithClock(now func() time.Time) EngineOption {
	return func(e *Engine) { e.now = now }
}

// WithIDSeed seeds the task id generator, for tests.
func WithIDSeed(stamp string) EngineOption {
	return func(e *Engine) { e.idStamp = stamp; e.idSeq = 0 }
}

// WithHistory attaches the task history recorder.
func WithHistory(recorder HistoryRecorder) EngineOption {
	return func(e *Engine) { e.history = recorder }
}

// NewEngine wires the engine. Dependencies are explicit: store, scratch,
// runner, providers and options come from the composition root.
func NewEngine(cfg Config, store Store, scratch Scratch, runner Runner, providers []Provider, logger *slog.Logger, opts ...EngineOption) *Engine {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	e := &Engine{
		cfg:       cfg,
		store:     store,
		scratch:   scratch,
		runner:    runner,
		estimator: routing.NewHeuristicEstimator(),
		cat:       newCatalog(cfg, providers, store),
		logger:    logger,
		now:       time.Now,
		live:      make(map[string]*liveTask),
		idNonce:   processNonce(),
	}
	for _, opt := range opts {
		opt(e)
	}
	e.startHeartbeat()
	return e
}

// processNonce returns the random part of this process's task ids.
func processNonce() string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // Never fails: crypto/rand aborts instead.
	return hex.EncodeToString(b[:])
}

// newTaskID returns t_ plus a UTC timestamp, a sequence and the process
// nonce: sortable by time, unique across processes and safe as a directory
// name. The caller must hold e.mu.
func (e *Engine) newTaskID() string {
	now := e.now().UTC()
	stamp := now.Format("20060102150405")
	if stamp != e.idStamp {
		e.idStamp = stamp
		e.idSeq = 0
	}
	e.idSeq++
	return fmt.Sprintf("t_%s%04d_%s", stamp, e.idSeq, e.idNonce)
}

// Submit validates and accepts a task, returning its record immediately.
func (e *Engine) Submit(ctx context.Context, req task.Request) (task.Task, error) {
	if err := req.Validate(); err != nil {
		return task.Task{}, err
	}
	if err := e.checkWorkspace(req.Workspace); err != nil {
		return task.Task{}, err
	}
	models, err := e.cat.snapshot(ctx, e.now())
	if err != nil {
		return task.Task{}, err
	}
	if len(models) == 0 {
		return task.Task{}, fmt.Errorf(
			"%w: no model is configured; run aurora-dispatch models add <provider/model> first",
			task.ErrNoModelsConfigured)
	}
	if req.Model != "" && !e.cat.has(req.Model) {
		return task.Task{}, fmt.Errorf("%w: %s is not configured", task.ErrModelNotFound, req.Model)
	}
	estimated := e.estimator.Estimate(req)
	chosen, err := routing.Select(models, estimated, req.Model, nil)
	if err != nil {
		return task.Task{}, err
	}
	if err := checkForcedAvailability(req, chosen); err != nil {
		return task.Task{}, err
	}
	t, err := e.record(req, estimated, chosen.ID)
	if err != nil {
		return task.Task{}, err
	}
	e.start(t, &attemptState{}, &loopState{excluded: exclusions{}})
	e.logger.Info("task submitted", "task", t.ID, "model", t.Model,
		"difficulty", string(t.EstimatedDifficulty), "workspace", t.Workspace)
	return t, nil
}

// checkWorkspace verifies the workspace exists and is an absolute directory.
func (e *Engine) checkWorkspace(workspace string) error {
	if err := validateWorkspacePath(workspace); err != nil {
		return err
	}
	info, err := os.Stat(workspace)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", task.ErrInvalidWorkspace, workspace, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", task.ErrInvalidWorkspace, workspace)
	}
	return nil
}

// checkForcedAvailability rejects a forced model that cannot run now and
// may not switch: waiting for a model that is unavailable (not merely
// limited) would never end.
func checkForcedAvailability(req task.Request, chosen routing.ModelInfo) error {
	if req.Model == "" || allowSwitch(req) {
		return nil
	}
	if chosen.Status == routing.ModelUnavailable || chosen.Status == routing.ModelCapped {
		return fmt.Errorf("%w: %s is unavailable and switching is not allowed", task.ErrModelUnavailable, req.Model)
	}
	return nil
}

// record builds the task record and stores it.
func (e *Engine) record(req task.Request, estimated task.Difficulty, model string) (task.Task, error) {
	e.mu.Lock()
	t := task.Task{
		ID:                  e.newTaskID(),
		Title:               req.Title,
		Instructions:        req.Instructions,
		Workspace:           req.Workspace,
		Outputs:             mustKinds(req.Outputs),
		Role:                task.Role(req.Role),
		Testing:             mustTesting(req.Testing),
		DifficultyHint:      task.Difficulty(req.DifficultyHint),
		EstimatedDifficulty: estimated,
		ForcedModel:         req.Model,
		AllowModelSwitch:    allowSwitch(req),
		ProtectedPaths:      append([]string(nil), req.ProtectedPaths...),
		Deliverables:        append([]string(nil), req.Deliverables...),
		TimeLimit:           req.TimeLimit,
		State:               task.StateQueued,
		Model:               model,
		CreatedAt:           e.now(),
		UpdatedAt:           e.now(),
	}
	e.mu.Unlock()
	if err := e.store.PutTask(context.Background(), t); err != nil {
		return task.Task{}, fmt.Errorf("%w: save task: %v", task.ErrInternal, err)
	}
	return t, nil
}

// allowSwitch applies the documented default: switching is allowed unless a
// model was forced, in which case it is off unless the supervisor asked.
func allowSwitch(req task.Request) bool {
	if req.AllowModelSwitch != nil {
		return *req.AllowModelSwitch
	}
	return req.Model == ""
}

// mustKinds converts validated raw outputs into kinds; Validate ran before.
func mustKinds(raw []string) []task.OutputKind {
	kinds, _ := task.ParseOutputKinds(raw)
	return kinds
}

// mustTesting converts a validated testing level; Validate ran before.
func mustTesting(raw string) task.Testing {
	level, _ := task.ParseTesting(raw)
	return level
}
