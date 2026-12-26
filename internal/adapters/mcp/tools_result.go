package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// getResultIn is the get_result input.
type getResultIn struct {
	TaskID  string   `json:"task_id" jsonschema:"The task id."`
	Include []string `json:"include,omitempty" jsonschema:"Optional content to return too: diff, documents or both. Without it only their sizes are returned. The files are in the workspace, so ask only for what you will read here."`
}

// The contents get_result returns only on request.
const (
	includeDiff      = "diff"
	includeDocuments = "documents"
)

// maxContentBytes bounds the diff, and the documents together, in one
// result: everything returned costs the calling agent context.
const maxContentBytes = 50_000

// resultOut mirrors the result bundle of the contract. files_changed and
// diff are best effort: they come from the harness tool events, and the files
// also from git.
type resultOut struct {
	Summary      string          `json:"summary"`
	FilesChanged []fileChangeOut `json:"files_changed"`
	Diff         string          `json:"diff,omitempty"`
	DiffBytes    int             `json:"diff_bytes"`
	Documents    []documentOut   `json:"documents"`
	// Truncated says that a requested content was cut at maxContentBytes.
	Truncated bool         `json:"truncated,omitempty"`
	Usage     []usageOut   `json:"usage"`
	Handoffs  []handoffOut `json:"handoffs"`
}

// fileChangeOut is one changed file entry.
type fileChangeOut struct {
	Path   string `json:"path"`
	Change string `json:"change"`
	Source string `json:"source,omitempty"`
}

// documentOut is one generated document.
type documentOut struct {
	Path    string `json:"path"`
	Bytes   int    `json:"bytes"`
	Content string `json:"content,omitempty"`
}

// handoffOut is one model change record.
type handoffOut struct {
	FromModel string `json:"from_model"`
	ToModel   string `json:"to_model"`
	Reason    string `json:"reason"`
	At        string `json:"at"`
}

// getResult returns the result bundle of a finished task.
func (s *Server) getResult(ctx context.Context, _ *mcp.CallToolRequest, in getResultIn) (*mcp.CallToolResult, resultOut, error) {
	for _, content := range in.Include {
		if content != includeDiff && content != includeDocuments {
			return failErr[resultOut](fmt.Errorf("%w: include accepts diff and documents, not %q", task.ErrInvalidArgument, content))
		}
	}
	bundle, err := s.engine.Result(ctx, in.TaskID)
	if err != nil {
		return failErr[resultOut](err)
	}
	return nil, newResultOut(bundle, in.Include), nil
}

// newResultOut renders a bundle with the requested contents.
func newResultOut(bundle task.ResultBundle, include []string) resultOut {
	out := resultOut{
		Summary:      bundle.Summary,
		DiffBytes:    len(bundle.Diff),
		FilesChanged: make([]fileChangeOut, 0, len(bundle.FilesChanged)),
		Documents:    make([]documentOut, 0, len(bundle.Documents)),
		Usage:        make([]usageOut, 0, len(bundle.Usage)),
		Handoffs:     make([]handoffOut, 0, len(bundle.Handoffs)),
	}
	for _, f := range bundle.FilesChanged {
		out.FilesChanged = append(out.FilesChanged, fileChangeOut{Path: f.Path, Change: f.Change, Source: f.Source})
	}
	if slices.Contains(include, includeDiff) {
		out.Diff = cut(bundle.Diff, maxContentBytes)
		out.Truncated = len(out.Diff) < len(bundle.Diff)
	}
	withDocuments, room := slices.Contains(include, includeDocuments), maxContentBytes
	for _, d := range bundle.Documents {
		doc := documentOut{Path: d.Path, Bytes: len(d.Content)}
		if withDocuments {
			doc.Content = cut(d.Content, room)
			room -= len(doc.Content)
			out.Truncated = out.Truncated || len(doc.Content) < len(d.Content)
		}
		out.Documents = append(out.Documents, doc)
	}
	out.Usage = appendUsageOuts(out.Usage, bundle.Usage)
	for _, h := range bundle.Handoffs {
		out.Handoffs = append(out.Handoffs, handoffOut{
			FromModel: h.FromModel, ToModel: h.ToModel, Reason: h.Reason, At: h.At.UTC().Format(rfc3339),
		})
	}
	return out
}

// cut shortens text to at most limit bytes, at the end of a line when there
// is one and never inside a character.
func cut(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	if end := strings.LastIndexByte(text[:limit], '\n'); end >= 0 {
		return text[:end+1]
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

// cancelTaskIn is the cancel_task input.
type cancelTaskIn struct {
	TaskID string `json:"task_id" jsonschema:"The task id."`
}

// cancelTask stops a task and returns its final state.
func (s *Server) cancelTask(ctx context.Context, _ *mcp.CallToolRequest, in cancelTaskIn) (*mcp.CallToolResult, taskSummary, error) {
	t, err := s.engine.Cancel(ctx, in.TaskID)
	if err != nil {
		return failErr[taskSummary](err)
	}
	summary := newSummary(t)
	if !t.State.Final() {
		summary.NextStep = cancelNextStep
	}
	return nil, summary, nil
}

// resumeTaskIn is the resume_task input.
type resumeTaskIn struct {
	TaskID           string `json:"task_id" jsonschema:"The task id."`
	Model            string `json:"model,omitempty" jsonschema:"Optional model to continue on, provider/model."`
	AllowModelSwitch *bool  `json:"allow_model_switch,omitempty" jsonschema:"Optional new value for the handoff permission."`
}

// resumeTask continues an interrupted or partial task, or one paused by a model
// limit.
func (s *Server) resumeTask(ctx context.Context, _ *mcp.CallToolRequest, in resumeTaskIn) (*mcp.CallToolResult, taskSummary, error) {
	t, err := s.engine.Resume(ctx, in.TaskID, in.Model, in.AllowModelSwitch)
	if err != nil {
		return failErr[taskSummary](err)
	}
	return nil, newSummary(t), nil
}

// getUsageIn is the get_usage input.
type getUsageIn struct {
	Since string `json:"since,omitempty" jsonschema:"Optional RFC3339 lower bound of the report window."`
	Until string `json:"until,omitempty" jsonschema:"Optional RFC3339 upper bound of the report window."`
	Model string `json:"model,omitempty" jsonschema:"Optional model id filter, provider/model."`
}

// usageTotalsOut is the aggregated usage report.
type usageTotalsOut struct {
	ByModel []usageOut    `json:"by_model"`
	ByDay   []dayUsageOut `json:"by_day"`
	// Summary explains the usage in plain words, per provider billing.
	Summary string `json:"summary,omitempty"`
	// Plans details every configured billing plan.
	Plans []planUsageOut `json:"plans,omitempty"`
}

// dayUsageOut is one day's aggregated usage.
type dayUsageOut struct {
	Date  string   `json:"date"`
	Usage usageOut `json:"usage"`
}

// getUsage aggregates the usage ledger, filtered and grouped.
func (s *Server) getUsage(ctx context.Context, _ *mcp.CallToolRequest, in getUsageIn) (*mcp.CallToolResult, usageTotalsOut, error) {
	from, err := parseTimeArg(in.Since, "since")
	if err != nil {
		return failErr[usageTotalsOut](err)
	}
	to, err := parseTimeArg(in.Until, "until")
	if err != nil {
		return failErr[usageTotalsOut](err)
	}
	totals, err := s.engine.UsageTotals(ctx, from, to, in.Model)
	if err != nil {
		return failErr[usageTotalsOut](err)
	}
	out := usageTotalsOut{
		ByModel: appendUsageOuts(make([]usageOut, 0, len(totals.ByModel)), totals.ByModel),
		ByDay:   make([]dayUsageOut, 0, len(totals.ByDay)),
	}
	for _, d := range totals.ByDay {
		usage := appendUsageOuts(make([]usageOut, 0, 1), []task.Usage{d.Usage})
		out.ByDay = append(out.ByDay, dayUsageOut{Date: d.Date, Usage: usage[0]})
	}
	s.explainUsage(ctx, from, to, &out)
	return nil, out, nil
}

// failErr is a generic adapter of engine errors to failed tool results.
func failErr[Out any](err error) (*mcp.CallToolResult, Out, error) {
	result, _ := fail(err)
	var zero Out
	return result, zero, nil
}

// errInvalid builds an invalid_argument error with context.
func errInvalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", task.ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// parseTimeArg parses an optional RFC3339 timestamp argument.
func parseTimeArg(raw, name string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, errInvalid("%s must be an RFC3339 timestamp: %v", name, err)
	}
	return &parsed, nil
}
