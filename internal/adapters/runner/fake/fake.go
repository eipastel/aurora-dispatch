// Package fake implements the core runner port with a scriptable worker for
// tests: it writes files, checkpoints and outcomes as scripted, without any
// model.
package fake

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/scratch"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Script is one scripted worker execution.
type Script struct {
	// Model is the model id this script applies to; "" applies to all.
	Model string
	// Outcome is returned to the engine.
	Outcome core.Outcome
	// Write lists relative paths and the content to create in the workspace.
	Write map[string]string
	// Checkpoint, when set, is written before returning.
	Checkpoint *task.Checkpoint
	// Delay simulates work before returning.
	Delay time.Duration

	consumed bool
}

// Runner executes scripts in place of a real worker.
type Runner struct {
	mu      sync.Mutex
	scripts []Script
	calls   []core.RunnerSpec
}

// New returns a runner executing the given scripts in order. The first
// script whose model matches (or that has no model) is consumed per call;
// the last script repeats when all were consumed. With no script matching,
// the default behavior simulates a well-behaved worker that writes every
// declared deliverable.
func New(scripts ...Script) *Runner {
	return &Runner{scripts: scripts}
}

// Calls returns the specs the runner received, in order.
func (r *Runner) Calls() []core.RunnerSpec {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]core.RunnerSpec, len(r.calls))
	copy(out, r.calls)
	return out
}

// Run implements the runner port by executing the next matching script. A
// runner without a matching script simulates a well-behaved worker: it
// writes every declared deliverable and completes.
func (r *Runner) Run(ctx context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	r.mu.Lock()
	r.calls = append(r.calls, spec)
	script := r.next(spec.Model)
	r.mu.Unlock()
	if script == nil {
		return r.defaultRun(spec), nil
	}
	if script.Delay > 0 {
		select {
		case <-ctx.Done():
			return core.Outcome{Status: core.OutcomeFailed, Detail: "cancelled"}, ctx.Err()
		case <-time.After(script.Delay):
		}
	}
	changes, docs, diff, err := writeFiles(spec.Workspace, script.Write)
	if err != nil {
		return core.Outcome{Status: core.OutcomeFailed, Detail: err.Error()}, nil
	}
	if script.Checkpoint != nil {
		if err := scratch.WriteCheckpointFile(spec.CheckpointPath, *script.Checkpoint); err != nil {
			return core.Outcome{Status: core.OutcomeFailed, Detail: err.Error()}, nil
		}
	}
	outcome := script.Outcome
	if outcome.Summary == "" {
		outcome.Summary = fmt.Sprintf("fake worker for %s wrote %d files", spec.Model, len(script.Write))
	}
	if outcome.Status == "" {
		outcome.Status = core.OutcomeCompleted
	}
	outcome.FilesChanged = append(outcome.FilesChanged, changes...)
	outcome.Diff = diff
	outcome.Documents = append(outcome.Documents, deliverableDocs(spec.Deliverables, docs)...)
	return outcome, nil
}

// defaultRun writes every declared deliverable and reports completion.
func (r *Runner) defaultRun(spec core.RunnerSpec) core.Outcome {
	contents := make(map[string]string, len(spec.Deliverables))
	for _, rel := range spec.Deliverables {
		contents[rel] = "fake output for " + rel
	}
	changes, docs, diff, err := writeFiles(spec.Workspace, contents)
	if err != nil {
		return core.Outcome{Status: core.OutcomeFailed, Detail: err.Error()}
	}
	summary := "fake worker completed the task"
	if len(spec.Deliverables) > 0 {
		summary = fmt.Sprintf("fake worker wrote %s", joinPaths(spec.Deliverables))
	}
	return core.Outcome{
		Status:       core.OutcomeCompleted,
		Summary:      summary,
		FilesChanged: changes,
		Diff:         diff,
		Documents:    deliverableDocs(spec.Deliverables, docs),
	}
}

// writeFiles writes contents into the workspace and reports the changes
// with a best-effort synthesized diff (all lines added).
func writeFiles(workspace string, contents map[string]string) ([]task.FileChange, []task.Document, string, error) {
	var changes []task.FileChange
	var docs []task.Document
	var diffs []string
	for rel, content := range contents {
		abs := filepath.Join(workspace, filepath.FromSlash(rel))
		kind := task.ChangeAdded
		if _, err := os.Stat(abs); err == nil {
			kind = task.ChangeModified
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, nil, "", err
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			return nil, nil, "", err
		}
		changes = append(changes, task.FileChange{Path: rel, Change: kind})
		docs = append(docs, task.Document{Path: rel, Content: content})
		diffs = append(diffs, addedDiff(rel, content))
	}
	return changes, docs, strings.Join(diffs, "\n"), nil
}

// addedDiff synthesizes a diff hunk for written content.
func addedDiff(rel, content string) string {
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n@@ -0,0 +1,%d @@\n", rel, rel, len(lines))
	for _, line := range lines {
		fmt.Fprintf(&b, "+%s\n", line)
	}
	return b.String()
}

// deliverableDocs keeps only the documents the task declared as
// deliverables, sorted.
func deliverableDocs(deliverables []string, docs []task.Document) []task.Document {
	wanted := map[string]bool{}
	for _, d := range deliverables {
		wanted[d] = true
	}
	var out []task.Document
	for _, d := range docs {
		if wanted[d.Path] {
			out = append(out, d)
		}
	}
	return out
}

// joinPaths renders a list of paths for a summary.
func joinPaths(paths []string) string {
	out := ""
	for i, p := range paths {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}

// next returns the first unconsumed script matching the model and marks it
// consumed; the last script repeats when all were consumed.
func (r *Runner) next(model string) *Script {
	for i := range r.scripts {
		if r.scripts[i].consumed {
			continue
		}
		if r.scripts[i].Model == "" || r.scripts[i].Model == model {
			r.scripts[i].consumed = true
			return &r.scripts[i]
		}
	}
	if len(r.scripts) == 0 {
		return nil
	}
	return &r.scripts[len(r.scripts)-1]
}

// Complete builds a completing script that writes one file.
func Complete(model, path, content, summary string) Script {
	return Script{
		Model:   model,
		Outcome: core.Outcome{Status: core.OutcomeCompleted, Summary: summary},
		Write:   map[string]string{path: content},
	}
}

// Limit builds a script that reports a quota exhaustion.
func Limit(model, reason string) Script {
	return Script{
		Model:   model,
		Outcome: core.Outcome{Status: core.OutcomeLimitHit, Detail: reason},
	}
}
