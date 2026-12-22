// Package routing estimates task difficulty and chooses the model that runs
// each task.
package routing

import (
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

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
	// ModelChecking means the account's usage was never read yet. It exists
	// only in listings: routing waits for the reading.
	ModelChecking ModelStatus = "checking"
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
	// Manual keeps the model out of automatic routing: it runs only the
	// tasks that force it.
	Manual bool
	// RunningTasks is how many tasks use the model right now or wait for it,
	// in every server process.
	RunningTasks int
	// TrackRecords says how the model's recent tasks ended, per difficulty.
	TrackRecords map[task.Difficulty]TrackRecord
}

// minTrackRecord is how many finished tasks it takes to judge a model.
const minTrackRecord = 5

// TrackRecord counts how recent tasks ended.
type TrackRecord struct {
	// Completed is how many tasks completed.
	Completed int
	// Failed is how many tasks failed.
	Failed int
}

// Unreliable reports whether most of enough recent tasks failed.
func (r TrackRecord) Unreliable() bool {
	return r.Completed+r.Failed >= minTrackRecord && r.Failed > r.Completed
}
