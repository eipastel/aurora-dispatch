package mcp

import (
	"context"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// submitTaskIn is the submit_task input.
type submitTaskIn struct {
	Instructions     string   `json:"instructions" jsonschema:"What to do."`
	Workspace        string   `json:"workspace" jsonschema:"Absolute path of an existing directory."`
	Output           []string `json:"output,omitempty" jsonschema:"Any of code, docs, explanation, analysis, review, research."`
	Role             string   `json:"role,omitempty" jsonschema:"The specialist that does the task: coder, reviewer (changes nothing, reports findings), tester (needs testing focused or full to run tests) or writer (documentation). Default: taken from output."`
	Testing          string   `json:"testing,omitempty" jsonschema:"How much the worker checks its work, always after writing everything: none (you check later), build (only that it compiles), focused (the quickest checks that cover the change, the default) or full (every check of the project). Use none or build when several workers write code at once, and run the tests once at the end."`
	DifficultyHint   string   `json:"difficulty_hint,omitempty" jsonschema:"How hard the task is: trivial, easy, medium, hard or critical. Always set it: you know the task, and it decides which model runs it. Without it the server guesses, medium at least."`
	Model            string   `json:"model,omitempty" jsonschema:"Forced model, provider/model. Force a manual model only when the user asked for it."`
	AllowModelSwitch *bool    `json:"allow_model_switch,omitempty" jsonschema:"Allow a handoff when the model hits its limit. Default true unless model is set."`
	ProtectedPaths   []string `json:"protected_paths,omitempty" jsonschema:"Globs relative to the workspace that must not be modified."`
	Deliverables     []string `json:"deliverables,omitempty" jsonschema:"Paths relative to the workspace that the task must produce exactly there. Optional: the worker creates the files the task needs anyway. Never for a summary or report of what was done."`
	Title            string   `json:"title,omitempty" jsonschema:"Short label for listings."`
	TimeLimitSeconds int      `json:"time_limit_seconds,omitempty" jsonschema:"How long one worker run may take, up to 86400. Default 14400 unless configured otherwise. A task stopped by it becomes interrupted and resume_task continues it."`
}

// submitTaskOut is the submit_task output.
type submitTaskOut struct {
	TaskID              string `json:"task_id"`
	State               string `json:"state"`
	EstimatedDifficulty string `json:"estimated_difficulty"`
	Model               string `json:"model"`
	NextStep            string `json:"next_step"`
	UpdateNotice        string `json:"update_notice,omitempty"`
}

// submitTask creates a task and returns immediately.
func (s *Server) submitTask(ctx context.Context, _ *mcp.CallToolRequest, in submitTaskIn) (*mcp.CallToolResult, submitTaskOut, error) {
	if in.TimeLimitSeconds < 0 || in.TimeLimitSeconds > int(task.MaxTimeLimit/time.Second) { // Before the conversion can overflow.
		return failErr[submitTaskOut](errInvalid("time_limit_seconds must be between 0 and %d", int(task.MaxTimeLimit/time.Second)))
	}
	req := task.Request{
		Instructions:     in.Instructions,
		Workspace:        normalizeWorkspace(in.Workspace),
		Outputs:          in.Output,
		Role:             in.Role,
		Testing:          in.Testing,
		DifficultyHint:   in.DifficultyHint,
		Model:            in.Model,
		AllowModelSwitch: in.AllowModelSwitch,
		ProtectedPaths:   in.ProtectedPaths,
		Deliverables:     in.Deliverables,
		Title:            in.Title,
		TimeLimit:        time.Duration(in.TimeLimitSeconds) * time.Second,
	}
	t, err := s.engine.Submit(ctx, req)
	if err != nil {
		return failErr[submitTaskOut](err)
	}
	s.remember(t.ID)
	return nil, submitTaskOut{
		TaskID:              t.ID,
		State:               string(t.State),
		EstimatedDifficulty: string(t.EstimatedDifficulty),
		Model:               t.Model,
		NextStep:            submitHint(t),
		UpdateNotice:        s.updateNotice(ctx),
	}, nil
}

// getTaskIn is the get_task input.
type getTaskIn struct {
	TaskID string `json:"task_id" jsonschema:"The task id."`
}

// getTask returns the current state and summary of one task.
func (s *Server) getTask(ctx context.Context, _ *mcp.CallToolRequest, in getTaskIn) (*mcp.CallToolResult, taskSummary, error) {
	t, err := s.engine.Get(ctx, in.TaskID)
	if err != nil {
		return failErr[taskSummary](err)
	}
	summary := newSummary(t)
	usage, usageErr := s.engine.TaskUsage(ctx, in.TaskID)
	if usageErr == nil {
		summary.Usage = appendUsageOuts(nil, usage)
	}
	return nil, summary, nil
}

// listTasksIn is the list_tasks input.
type listTasksIn struct {
	State string `json:"state,omitempty" jsonschema:"Optional state filter, for example running."`
	Limit int    `json:"limit,omitempty" jsonschema:"How many tasks to return, newest first. Default 20, maximum 200."`
}

// The bounds of list_tasks: every task listed costs the agent context.
const (
	defaultListLimit = 20
	maxListLimit     = 200
)

// listTasksOut is the list_tasks output.
type listTasksOut struct {
	Tasks []taskSummary `json:"tasks"`
	Total int           `json:"total"`
}

// listTasks returns the summary of the newest tasks, optionally filtered.
func (s *Server) listTasks(ctx context.Context, _ *mcp.CallToolRequest, in listTasksIn) (*mcp.CallToolResult, listTasksOut, error) {
	var state task.State
	if in.State != "" {
		state = task.State(in.State)
		if !state.Valid() {
			return failErr[listTasksOut](errInvalid("unknown state %q", in.State))
		}
	}
	limit := in.Limit
	switch {
	case limit < 0 || limit > maxListLimit:
		return failErr[listTasksOut](errInvalid("limit must be between 1 and %d", maxListLimit))
	case limit == 0:
		limit = defaultListLimit
	}
	tasks, total, err := s.engine.List(ctx, state, limit)
	if err != nil {
		return failErr[listTasksOut](err)
	}
	out := listTasksOut{Tasks: make([]taskSummary, 0, len(tasks)), Total: total}
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, newSummary(t))
	}
	return nil, out, nil
}

// waitTasksIn is the wait_tasks input.
type waitTasksIn struct {
	TaskIDs []string `json:"task_ids,omitempty" jsonschema:"Tasks to wait for. Pass the ids you got from submit_task. Omitting them waits only for tasks submitted through this same connection."`
	Mode    string   `json:"mode,omitempty" jsonschema:"any or all. Default all."`
	Timeout float64  `json:"timeout,omitempty" jsonschema:"Seconds. Default 60, maximum 600."`
}

// waitTasksOut is the wait_tasks output.
type waitTasksOut struct {
	Tasks    []taskSummary `json:"tasks"`
	TimedOut bool          `json:"timed_out"`
	Pending  int           `json:"pending"`
	NextStep string        `json:"next_step,omitempty"`
	// UpdateNotice is here too, because a long session may never submit again.
	UpdateNotice string `json:"update_notice,omitempty"`
}

// waitTasks blocks until the condition is met or the timeout passes.
func (s *Server) waitTasks(ctx context.Context, _ *mcp.CallToolRequest, in waitTasksIn) (*mcp.CallToolResult, waitTasksOut, error) {
	mode := in.Mode
	if mode == "" {
		mode = "all"
	}
	ids := in.TaskIDs
	if len(ids) == 0 {
		ids = s.unreportedIDs()
		if len(ids) == 0 {
			return nil, waitTasksOut{Tasks: []taskSummary{}, NextStep: untrackedNextStep, UpdateNotice: s.updateNotice(ctx)}, nil
		}
	}
	tasks, timedOut, err := s.engine.Wait(ctx, ids, mode, in.Timeout)
	if err != nil {
		return failErr[waitTasksOut](err)
	}
	out := waitTasksOut{Tasks: make([]taskSummary, 0, len(tasks)), TimedOut: timedOut, UpdateNotice: s.updateNotice(ctx)}
	resumable := false
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, newSummary(t))
		resumable = resumable || t.State.Resumable()
		if t.State.Final() {
			s.markReported(t.ID)
		} else {
			out.Pending++
		}
	}
	switch {
	case out.Pending > 0:
		out.NextStep = pendingNextStep
	case resumable:
		out.NextStep = resumableNextStep
	}
	return nil, out, nil
}

// remember records a task id submitted through this server.
func (s *Server) remember(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mine = append(s.mine, id)
}

// unreportedIDs returns the tasks submitted through this server whose final
// state wait_tasks has not yet delivered. A task that finished before the
// agent called wait_tasks is still returned once, so its result is never lost.
func (s *Server) unreportedIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for _, id := range s.mine {
		if !s.reported[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

// markReported records that wait_tasks delivered the final state of a task.
func (s *Server) markReported(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reported == nil {
		s.reported = make(map[string]bool)
	}
	s.reported[id] = true
}

// normalizeWorkspace accepts an absolute path in either slash style (for
// example C:/Users/me/project on Windows) and trailing separators, returning
// the clean native form. Other values pass through so validation reports them.
func normalizeWorkspace(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return path
}
