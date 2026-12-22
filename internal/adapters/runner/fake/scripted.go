package fake

import (
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// ScriptStep mirrors a scripted step from configuration. It lives here so
// the composition root can translate platform configuration into scripts
// without importing platform.
type ScriptStep struct {
	// Model selects the step by model id; empty matches any model.
	Model string
	// Status is completed, limit_hit, timed_out or failed. Default completed.
	Status string
	// Summary is the worker's final message.
	Summary string
	// Detail explains failures or limits.
	Detail string
	// Write maps workspace-relative paths to file contents.
	Write map[string]string
	// Checkpoint is written to the run dir before returning.
	Checkpoint *task.Checkpoint
	// Delay simulates work.
	Delay time.Duration
}

// ScriptsFromSteps translates configuration steps into runner scripts.
func ScriptsFromSteps(steps []ScriptStep) []Script {
	scripts := make([]Script, 0, len(steps))
	for _, s := range steps {
		script := Script{
			Model: s.Model,
			Write: s.Write,
			Delay: s.Delay,
			Outcome: core.Outcome{
				Status:  outcomeStatus(s.Status),
				Summary: s.Summary,
				Detail:  s.Detail,
			},
		}
		if s.Checkpoint != nil {
			cp := *s.Checkpoint
			script.Checkpoint = &cp
		}
		scripts = append(scripts, script)
	}
	return scripts
}

// outcomeStatus maps the config vocabulary onto outcome statuses.
func outcomeStatus(s string) core.OutcomeStatus {
	switch s {
	case "limit_hit":
		return core.OutcomeLimitHit
	case "timed_out":
		return core.OutcomeTimedOut
	case "failed":
		return core.OutcomeFailed
	default:
		return core.OutcomeCompleted
	}
}

// NewScripted returns a runner executing translated configuration steps.
func NewScripted(steps []ScriptStep) *Runner {
	return New(ScriptsFromSteps(steps)...)
}
