package task

import "time"

// Task is one unit of delegated work with its lifecycle data.
type Task struct {
	// ID uniquely identifies the task.
	ID string
	// Title is a short label for listings, may be empty.
	Title string
	// Instructions is the supervisor's description of what to do.
	Instructions string
	// Workspace is the absolute directory the task works in.
	Workspace string
	// Outputs lists the requested output kinds.
	Outputs []OutputKind
	// Role is the working method the supervisor asked for, empty when it
	// follows from the outputs.
	Role Role
	// Testing is how much the worker checks its own work.
	Testing Testing
	// DifficultyHint is the supervisor's hint, empty when not given.
	DifficultyHint Difficulty
	// EstimatedDifficulty is the router's own estimate.
	EstimatedDifficulty Difficulty
	// ForcedModel is the model the supervisor required, empty when none.
	ForcedModel string
	// AllowModelSwitch says whether a handoff may change the model.
	AllowModelSwitch bool
	// ProtectedPaths lists globs, relative to the workspace, that must not
	// be modified.
	ProtectedPaths []string
	// Deliverables lists paths, relative to the workspace, where the
	// requested output must be written.
	Deliverables []string
	// TimeLimit caps each worker run; zero means the configured default.
	TimeLimit time.Duration
	// State is the current lifecycle state.
	State State
	// Model is the model the current or last worker used.
	Model string
	// HandoffCount counts how many times the task changed model.
	HandoffCount int
	// Handoffs records every model change.
	Handoffs []HandoffRecord
	// Progress is a short text from the latest checkpoint.
	Progress string
	// Error explains why State is StateFailed or StateInterrupted, and what
	// is missing when it is StatePartial.
	Error string
	// CreatedAt is when the task was submitted.
	CreatedAt time.Time
	// UpdatedAt is when the task last changed.
	UpdatedAt time.Time
}

// HandoffRecord documents one model change.
type HandoffRecord struct {
	// FromModel is the model that hit its limit.
	FromModel string
	// ToModel is the model that took over.
	ToModel string
	// Reason explains why the task moved.
	Reason string
	// At is when the handoff happened.
	At time.Time
}
