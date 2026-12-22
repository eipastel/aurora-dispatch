package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
)

// listModelsIn is the list_models input; the tool takes no arguments.
type listModelsIn struct{}

// modelOut is one model of the list_models output.
type modelOut struct {
	ID              string       `json:"id"`
	Status          string       `json:"status"`
	Quota           int64        `json:"quota,omitempty"`
	QuotaUnit       string       `json:"quota_unit,omitempty"`
	ResetsAt        string       `json:"resets_at,omitempty"`
	DifficultyRange difficultyRg `json:"difficulty_range"`
	Manual          bool         `json:"manual,omitempty"`
	RunningTasks    int          `json:"running_tasks"`
	RecentCompleted int          `json:"recent_completed"`
	RecentFailed    int          `json:"recent_failed"`
}

// difficultyRg is the difficulty range of a model.
type difficultyRg struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

// listModelsOut is the list_models output.
type listModelsOut struct {
	Models []modelOut `json:"models"`
}

// listModels returns every configured model with live status.
func (s *Server) listModels(ctx context.Context, _ *mcp.CallToolRequest, _ listModelsIn) (*mcp.CallToolResult, listModelsOut, error) {
	models, err := s.engine.Models(ctx)
	if err != nil {
		return failErr[listModelsOut](err)
	}
	out := listModelsOut{Models: make([]modelOut, 0, len(models))}
	for _, m := range models {
		out.Models = append(out.Models, toModelOut(m))
	}
	return nil, out, nil
}

// toModelOut projects a model info onto the contract.
func toModelOut(m routing.ModelInfo) modelOut {
	out := modelOut{
		ID:           m.ID,
		Status:       string(m.Status),
		Quota:        m.Quota,
		QuotaUnit:    m.QuotaUnit,
		Manual:       m.Manual,
		RunningTasks: m.RunningTasks,
		DifficultyRange: difficultyRg{
			Min: m.DifficultyRange.Min,
			Max: m.DifficultyRange.Max,
		},
	}
	for _, r := range m.TrackRecords {
		out.RecentCompleted += r.Completed
		out.RecentFailed += r.Failed
	}
	if !m.ResetsAt.IsZero() {
		out.ResetsAt = m.ResetsAt.UTC().Format(rfc3339)
	}
	return out
}
