// Package routing estimates task difficulty and chooses the model that runs
// each task.
package routing

import "time"

// ModelStatus says whether a model can take work now.
type ModelStatus string

// The model statuses.
const (
	// ModelAvailable means the model can run tasks now.
	ModelAvailable ModelStatus = "available"
	// ModelLimited means the model hit its quota and cannot run now.
	ModelLimited ModelStatus = "limited"
	// ModelCapped means the account reached a hard usage cap set by the
	// operator, so it must not be used even when the caller forces it.
	ModelCapped ModelStatus = "capped"
	// ModelUnavailable means the model cannot run now for another reason.
	ModelUnavailable ModelStatus = "unavailable"
)

// DifficultyRange is the easiest and hardest difficulty a model should
// receive.
type DifficultyRange struct {
	// Min is the easiest difficulty routed to the model.
	Min string
	// Max is the hardest difficulty routed to the model.
	Max string
}

// ModelInfo describes one model the router can choose.
type ModelInfo struct {
	// ID is <provider>/<model>.
	ID string
	// Status is the current availability.
	Status ModelStatus
	// Quota is the remaining amount in QuotaUnit, when reported.
	Quota int64
	// QuotaUnit names what Quota counts, empty when unknown.
	QuotaUnit string
	// ResetsAt is when the quota resets, zero when unknown.
	ResetsAt time.Time
	// DifficultyRange is the range the router sends to this model.
	DifficultyRange DifficultyRange
	// RunningTasks is how many tasks use the model right now.
	RunningTasks int
}
