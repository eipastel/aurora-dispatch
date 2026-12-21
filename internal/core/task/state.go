// Package task holds the task domain: lifecycle states, difficulty,
// checkpoints and result bundles.
package task

// State is one value of the task lifecycle.
type State string

// The lifecycle states, in the order they can occur.
const (
	// StateQueued means the task was accepted but no worker started yet.
	StateQueued State = "queued"
	// StateRunning means a worker is executing the task.
	StateRunning State = "running"
	// StatePausedByLimit means the current model hit its limit and the task
	// waits for a handoff, a quota reset or an explicit resume.
	StatePausedByLimit State = "paused_by_limit"
	// StateCompleted means the task finished successfully.
	StateCompleted State = "completed"
	// StateFailed means the task ended in error.
	StateFailed State = "failed"
	// StateCancelled means the task was stopped by the supervisor.
	StateCancelled State = "cancelled"
)

// transitions lists the legal moves of the lifecycle.
var transitions = map[State][]State{
	StateQueued:        {StateRunning, StateFailed, StateCancelled},
	StateRunning:       {StatePausedByLimit, StateCompleted, StateFailed, StateCancelled},
	StatePausedByLimit: {StateRunning, StateFailed, StateCancelled},
}

// Final reports whether the state ends the task.
func (s State) Final() bool {
	return s == StateCompleted || s == StateFailed || s == StateCancelled
}

// CanTransition reports whether moving from s to to is legal.
func (s State) CanTransition(to State) bool {
	if s == to {
		return false
	}
	for _, next := range transitions[s] {
		if next == to {
			return true
		}
	}
	return false
}

// Valid reports whether s is a known state value.
func (s State) Valid() bool {
	switch s {
	case StateQueued, StateRunning, StatePausedByLimit,
		StateCompleted, StateFailed, StateCancelled:
		return true
	}
	return false
}
