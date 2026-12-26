package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// finalWriteTimeout bounds the writes that record how a task ended.
const finalWriteTimeout = 10 * time.Second

// finalContext detaches the last writes of a task from its own context,
// which is already cancelled on cancel and shutdown.
func finalContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), finalWriteTimeout)
}

// finalizeFailed stores the failed state. The worker's partial changes stay
// in the workspace: other sessions may legitimately be working in it
// (ADR-0011).
func (e *Engine) finalizeFailed(ctx context.Context, t task.Task, st *attemptState, detail string) {
	summary := fmt.Sprintf("The task failed: %s The worker's changes remain in the workspace.", detail)
	outcome := Outcome{Status: OutcomeFailed, Summary: summary + st.lastMessage(), Detail: detail}
	e.finalize(ctx, t, task.StateFailed, st, outcome)
}

// lastMessage renders what the worker said last, for a task it did not finish.
func (st *attemptState) lastMessage() string {
	if st.message == "" {
		return ""
	}
	return "\n\nThe worker's last message:\n" + st.message
}

// finalizeCancelled stores the cancelled state without touching the
// workspace (ADR-0011).
func (e *Engine) finalizeCancelled(ctx context.Context, t task.Task, st *attemptState) {
	outcome := Outcome{
		Status:  OutcomeFailed,
		Summary: "Task cancelled by the supervisor.",
		Detail:  "cancelled",
	}
	e.finalize(ctx, t, task.StateCancelled, st, outcome)
}

// finalize is the single exit path to a final state: it records the result
// bundle, the usage ledger and the task history, and stores the transition.
// The workspace is never touched: other sessions may legitimately be working
// in it (ADR-0011).
func (e *Engine) finalize(ctx context.Context, t task.Task, final task.State, st *attemptState, outcome Outcome) {
	ctx, cancel := finalContext(ctx)
	defer cancel()
	stored, err := e.store.Task(ctx, t.ID)
	if err != nil {
		e.logger.Error("load task for finalize", "task", t.ID, "error", err)
		return
	}
	if !stored.State.CanTransition(final) {
		e.logger.Error("illegal final transition", "task", t.ID, "from", string(stored.State), "to", string(final))
		return
	}
	bundle := e.bundle(stored, final, st, outcome)
	if final.Resumable() {
		e.keepCheckpoint(ctx, t.ID)
	}
	// Keep the last progress line on the record: the checkpoints are purged.
	stored = e.withProgress(ctx, stored)
	stored.State = final
	if final == task.StateFailed || final.Resumable() {
		stored.Error = outcome.Detail
	}
	stored.UpdatedAt = e.now()
	// Removed before the state is published: whoever sees the task finished
	// finds no run directory left.
	e.removeRun(t.ID)
	// Stored before the state too, so a finished task always has its result.
	if err := e.store.PutResult(ctx, t.ID, bundle, e.now().Add(e.cfg.Retention)); err != nil {
		e.logger.Error("store result bundle", "task", t.ID, "error", err)
	}
	if err := e.store.PutTask(ctx, stored); err != nil {
		e.logger.Error("store final transition", "task", t.ID, "error", err)
		return
	}
	e.writeHistory(ctx, stored, bundle)
	e.logger.Info("task finished", "task", t.ID, "state", string(final),
		"changes", len(bundle.FilesChanged), "cost_usd", totalCost(bundle.Usage))
}

// bundle assembles the result bundle from what the worker reported.
func (e *Engine) bundle(t task.Task, final task.State, st *attemptState, outcome Outcome) task.ResultBundle {
	return task.ResultBundle{
		Summary:      strings.Join(append([]string{summaryFor(final, outcome, st.files)}, st.notes...), "\n\n"),
		FilesChanged: st.files,
		Diff:         strings.Join(st.diffs, "\n"),
		Documents:    st.docs,
		Usage:        mergeUsage(st.usage),
		Handoffs:     t.Handoffs,
	}
}

// writeHistory appends the standardized history record, best effort.
func (e *Engine) writeHistory(ctx context.Context, t task.Task, bundle task.ResultBundle) {
	if e.history == nil {
		return
	}
	totals := task.Usage{}
	for _, u := range bundle.Usage {
		totals.Add(u)
	}
	models := make([]string, 0, len(bundle.Usage))
	for _, u := range bundle.Usage {
		models = append(models, u.Model)
	}
	record := HistoryRecord{
		TaskID:          t.ID,
		Title:           t.Title,
		Workspace:       t.Workspace,
		State:           t.State,
		CreatedAt:       t.CreatedAt,
		UpdatedAt:       t.UpdatedAt,
		Models:          models,
		DurationSeconds: totals.DurationSeconds,
		InputTokens:     totals.InputTokens,
		OutputTokens:    totals.OutputTokens,
		CostUSD:         totals.CostUSD,
		ChangedFiles:    len(bundle.FilesChanged),
		HandoffCount:    t.HandoffCount,
		Summary:         truncateSummary(bundle.Summary),
	}
	if err := e.history.Record(ctx, record); err != nil {
		e.logger.Error("write history failed", "task", t.ID, "error", err)
	}
}

// truncateSummary shortens the summary to one sentence of at most 200
// characters for the history.
func truncateSummary(summary string) string {
	summary = strings.ReplaceAll(summary, "\n", " ")
	summary = strings.TrimSpace(summary)
	if i := strings.Index(summary, ". "); i >= 0 {
		summary = summary[:i+1]
	}
	if len(summary) > 200 {
		cut := 197
		for !utf8.RuneStart(summary[cut]) {
			cut--
		}
		summary = summary[:cut] + "..."
	}
	return summary
}

// mergeUsage sums usage per model, sorted by model id.
func mergeUsage(entries []task.Usage) []task.Usage {
	byModel := make(map[string]*task.Usage)
	for _, u := range entries {
		agg, ok := byModel[u.Model]
		if !ok {
			copied := u
			agg = &copied
			byModel[u.Model] = agg
			continue
		}
		agg.Add(u)
	}
	models := make([]string, 0, len(byModel))
	for id := range byModel {
		models = append(models, id)
	}
	sort.Strings(models)
	out := make([]task.Usage, 0, len(models))
	for _, id := range models {
		out = append(out, *byModel[id])
	}
	return out
}

// totalCost sums the cost of every usage entry.
func totalCost(entries []task.Usage) float64 {
	total := 0.0
	for _, u := range entries {
		total += u.CostUSD
	}
	return total
}

// summaryFor builds the human summary of the bundle.
func summaryFor(final task.State, outcome Outcome, changes []task.FileChange) string {
	switch final {
	case task.StateCompleted:
		return fmt.Sprintf("%s Files changed: %d.", outcome.Summary, len(changes))
	case task.StatePartial:
		return fmt.Sprintf("%s Missing: %s. Files changed: %d.", outcome.Summary, strings.TrimSuffix(outcome.Detail, "."), len(changes))
	case task.StateCancelled:
		return fmt.Sprintf("%s The worker's changes remain in the workspace.", outcome.Summary)
	default:
		return outcome.Summary
	}
}
