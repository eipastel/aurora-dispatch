// Package history writes the standardized task history outside any
// workspace: one line per finished task in history/index.jsonl and one
// fixed-format markdown file per task in history/YYYY/MM/<task-id>.md
// (format documented in docs/history-format.md).
package history

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// Recorder appends finished tasks to the history files.
type Recorder struct {
	dir string
}

// New returns a recorder rooted at the history directory.
func New(dir string) *Recorder { return &Recorder{dir: dir} }

// indexLine is the JSON shape of one index.jsonl line.
type indexLine struct {
	TaskID          string  `json:"task_id"`
	Title           string  `json:"title,omitempty"`
	Workspace       string  `json:"workspace"`
	State           string  `json:"state"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	Models          string  `json:"models"`
	DurationSeconds float64 `json:"duration_seconds"`
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	CostUSD         float64 `json:"cost_usd"`
	ChangedFiles    int     `json:"changed_files"`
	HandoffCount    int     `json:"handoff_count"`
	Summary         string  `json:"summary"`
}

// Record appends the index line and writes the markdown summary file.
func (r *Recorder) Record(_ context.Context, rec core.HistoryRecord) error {
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return fmt.Errorf("history: create dir: %w", err)
	}
	if err := r.appendIndex(rec); err != nil {
		return err
	}
	return r.writeMarkdown(rec)
}

// appendIndex appends one JSON line to index.jsonl.
func (r *Recorder) appendIndex(rec core.HistoryRecord) error {
	line := indexLine{
		TaskID:          rec.TaskID,
		Title:           rec.Title,
		Workspace:       rec.Workspace,
		State:           string(rec.State),
		CreatedAt:       rec.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       rec.UpdatedAt.UTC().Format(time.RFC3339),
		Models:          strings.Join(rec.Models, ","),
		DurationSeconds: rec.DurationSeconds,
		InputTokens:     rec.InputTokens,
		OutputTokens:    rec.OutputTokens,
		CostUSD:         rec.CostUSD,
		ChangedFiles:    rec.ChangedFiles,
		HandoffCount:    rec.HandoffCount,
		Summary:         rec.Summary,
	}
	data, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("history: encode line: %w", err)
	}
	path := filepath.Join(r.dir, "index.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("history: open index: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("history: append index: %w", err)
	}
	return nil
}

// markdownPath is the per-task markdown file path.
func (r *Recorder) markdownPath(rec core.HistoryRecord) string {
	month := rec.UpdatedAt.UTC().Format("2006/01")
	return filepath.Join(r.dir, month, rec.TaskID+".md")
}

// writeMarkdown writes the fixed-format summary file.
func (r *Recorder) writeMarkdown(rec core.HistoryRecord) error {
	path := r.markdownPath(rec)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("history: create month dir: %w", err)
	}
	body := fmt.Sprintf(
		"# Task %s\n\n- Title: %s\n- Outcome: %s\n- Model: %s\n- Tokens: %d in / %d out\n- Cost: %.6f USD\n- Files changed: %d\n- Handoffs: %d\n- Duration: %.1f s\n\n%s\n\n%s\n",
		rec.TaskID,
		orDefault(rec.Title, "(untitled)"),
		string(rec.State),
		strings.Join(rec.Models, ", "),
		rec.InputTokens,
		rec.OutputTokens,
		rec.CostUSD,
		rec.ChangedFiles,
		rec.HandoffCount,
		rec.DurationSeconds,
		rec.Summary,
		rec.Workspace,
	)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return fmt.Errorf("history: write markdown: %w", err)
	}
	return nil
}

// orDefault returns fallback when s is empty.
func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// Entry is one parsed index line plus its raw JSON, for readers.
type Entry struct {
	TaskID    string
	Title     string
	Workspace string
	State     string
	UpdatedAt time.Time
	Models    string
	Tokens    int64
	CostUSD   float64
	Changed   int
	Handoffs  int
	Summary   string
}

// ReadLast returns the last N index entries, newest first.
func ReadLast(dir string, n int) ([]Entry, error) {
	path := filepath.Join(dir, "index.jsonl")
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("history: open index: %w", err)
	}
	defer func() { _ = f.Close() }()
	var entries []Entry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var line indexLine
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			continue // Tolerate partial or corrupt lines.
		}
		updatedAt, _ := time.Parse(time.RFC3339, line.UpdatedAt)
		entries = append(entries, Entry{
			TaskID:    line.TaskID,
			Title:     line.Title,
			Workspace: line.Workspace,
			State:     line.State,
			UpdatedAt: updatedAt,
			Models:    line.Models,
			Tokens:    line.InputTokens + line.OutputTokens,
			CostUSD:   line.CostUSD,
			Changed:   line.ChangedFiles,
			Handoffs:  line.HandoffCount,
			Summary:   line.Summary,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("history: read index: %w", err)
	}
	// Newest last in the file; return newest first.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	if n > 0 && len(entries) > n {
		entries = entries[:n]
	}
	return entries, nil
}

// Prune deletes markdown files older than the retention window and rewrites
// the index without their lines. Old files are removed; the index keeps only
// recent entries.
func Prune(dir string, days int, now time.Time) error {
	if days <= 0 {
		return nil
	}
	cutoff := now.AddDate(0, 0, -days)
	entries, err := readAll(dir)
	if err != nil {
		return err
	}
	var keep []indexLine
	seen := map[string]bool{}
	for _, e := range entries {
		updatedAt, _ := time.Parse(time.RFC3339, e.UpdatedAt)
		if updatedAt.Before(cutoff) {
			month := updatedAt.UTC().Format("2006/01")
			_ = os.Remove(filepath.Join(dir, month, e.TaskID+".md"))
			continue
		}
		seen[e.TaskID] = true
		keep = append(keep, e)
	}
	// Other server processes append to the index, so it is rewritten only
	// when something expired.
	if len(keep) == len(entries) {
		return nil
	}
	return rewriteIndex(dir, keep)
}

// readAll parses every index line.
func readAll(dir string) ([]indexLine, error) {
	path := filepath.Join(dir, "index.jsonl")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("history: read index: %w", err)
	}
	var lines []indexLine
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var parsed indexLine
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			continue
		}
		lines = append(lines, parsed)
	}
	return lines, nil
}

// rewriteIndex replaces index.jsonl with the kept lines.
func rewriteIndex(dir string, keep []indexLine) error {
	path := filepath.Join(dir, "index.jsonl")
	var b strings.Builder
	for _, line := range keep {
		data, err := json.Marshal(line)
		if err != nil {
			return fmt.Errorf("history: encode line: %w", err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return replaceFile(path, b.String())
}

// replaceFile swaps the content of path at once, so no reader sees half of
// it.
func replaceFile(path, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "index-*.tmp")
	if err != nil {
		return fmt.Errorf("history: create temp index: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // No-op after the rename.
	_, err = tmp.WriteString(content)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("history: write temp index: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("history: replace index: %w", err)
	}
	return nil
}
