package mcp

import (
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// taskSummary is the summary shape shared by get_task, list_tasks and
// wait_tasks.
type taskSummary struct {
	TaskID              string `json:"task_id"`
	Title               string `json:"title,omitempty"`
	State               string `json:"state"`
	EstimatedDifficulty string `json:"estimated_difficulty"`
	DifficultyHint      string `json:"difficulty_hint,omitempty"`
	Model               string `json:"model"`
	Handoffs            int    `json:"handoffs"`
	Progress            string `json:"progress,omitempty"`
	CreatedAt           string `json:"created_at"`
	UpdatedAt           string `json:"updated_at"`
	Error               string `json:"error,omitempty"`
	// Missing says what a partial task did not deliver.
	Missing  string     `json:"missing,omitempty"`
	Role     string     `json:"role,omitempty"`
	Testing  string     `json:"testing,omitempty"`
	Outputs  []string   `json:"outputs,omitempty"`
	Usage    []usageOut `json:"usage,omitempty"`
	NextStep string     `json:"next_step,omitempty"`
}

// newSummary projects a task record onto the contract summary.
func newSummary(t task.Task) taskSummary {
	s := taskSummary{
		TaskID:              t.ID,
		Title:               t.Title,
		State:               string(t.State),
		EstimatedDifficulty: string(t.EstimatedDifficulty),
		DifficultyHint:      string(t.DifficultyHint),
		Model:               t.Model,
		Handoffs:            t.HandoffCount,
		Progress:            t.Progress,
		CreatedAt:           t.CreatedAt.UTC().Format(rfc3339),
		UpdatedAt:           t.UpdatedAt.UTC().Format(rfc3339),
		Error:               t.Error,
		Role:                string(t.EffectiveRole()),
		Testing:             string(t.Testing),
	}
	if t.State == task.StatePartial {
		s.Error, s.Missing = "", t.Error
	}
	for _, k := range t.Outputs {
		s.Outputs = append(s.Outputs, string(k))
	}
	return s
}

// usageOut is one usage entry: one model's totals, or one attempt.
type usageOut struct {
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Steps            int     `json:"steps"`
	CostUSD          float64 `json:"cost_usd"`
	DurationSeconds  float64 `json:"duration_seconds"`
}

// newUsageOut projects a usage record onto the contract.
func newUsageOut(u task.Usage) usageOut {
	return usageOut{
		Provider:         u.Provider,
		Model:            u.Model,
		InputTokens:      u.InputTokens,
		OutputTokens:     u.OutputTokens,
		ReasoningTokens:  u.ReasoningTokens,
		CacheReadTokens:  u.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens,
		Steps:            u.Steps,
		CostUSD:          u.CostUSD,
		DurationSeconds:  u.DurationSeconds,
	}
}

// appendUsageOuts projects a list of usage records.
func appendUsageOuts(out []usageOut, usage []task.Usage) []usageOut {
	for _, u := range usage {
		out = append(out, newUsageOut(u))
	}
	return out
}

// rfc3339 is the timestamp layout of the contract.
const rfc3339 = "2006-01-02T15:04:05Z07:00"
