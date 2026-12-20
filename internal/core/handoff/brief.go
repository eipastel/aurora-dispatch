// Package handoff builds the brief that lets a new model continue a task
// exactly where the previous one stopped.
package handoff

import (
	"fmt"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Brief is the text given to the new worker.
type Brief struct {
	// Text is the full brief ready to prepend to the instructions.
	Text string
}

// Build creates the handoff brief from the task and its latest checkpoint.
// An empty checkpoint still produces a useful brief: what is known is the
// task, the previous model and the limit reason.
func Build(t task.Task, cp task.Checkpoint, fromModel, reason string, now time.Time) Brief {
	var b strings.Builder
	fmt.Fprintf(&b, "HANDOFF BRIEF — generated %s\n", now.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "The previous worker ran on model %s and stopped because: %s.\n", fromModel, reason)
	fmt.Fprintf(&b, "You are continuing the SAME task. Do not restart finished work.\n\n")
	if t.Title != "" {
		fmt.Fprintf(&b, "Task: %s\n", t.Title)
	}
	if len(t.Deliverables) > 0 {
		fmt.Fprintf(&b, "Required deliverables: %s\n", strings.Join(t.Deliverables, ", "))
	}
	if cp.UpdatedAt.IsZero() && cp.Plan == "" && len(cp.Done) == 0 {
		b.WriteString("\nThe previous worker left no checkpoint. Inspect the workspace state before acting: previous changes may already be on disk.\n")
		return Brief{Text: b.String()}
	}
	b.WriteString("\nProgress from the last checkpoint")
	if !cp.UpdatedAt.IsZero() {
		fmt.Fprintf(&b, " (written %s)", cp.UpdatedAt.UTC().Format(time.RFC3339))
	}
	b.WriteString(":\n")
	if cp.Plan != "" {
		fmt.Fprintf(&b, "Plan: %s\n", cp.Plan)
	}
	if len(cp.Done) > 0 {
		b.WriteString("Finished steps:\n")
		for _, s := range cp.Done {
			fmt.Fprintf(&b, "  - %s\n", s)
		}
	}
	if len(cp.FilesTouched) > 0 {
		fmt.Fprintf(&b, "Files already touched: %s\n", strings.Join(cp.FilesTouched, ", "))
	}
	if len(cp.Remaining) > 0 {
		b.WriteString("Still to do:\n")
		for _, s := range cp.Remaining {
			fmt.Fprintf(&b, "  - %s\n", s)
		}
	}
	if cp.Note != "" {
		fmt.Fprintf(&b, "Notes from the previous worker: %s\n", cp.Note)
	}
	return Brief{Text: b.String()}
}
