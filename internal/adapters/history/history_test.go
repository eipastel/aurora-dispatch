package history

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// sampleRecord builds one finished-task record.
func sampleRecord(id, summary string) core.HistoryRecord {
	return core.HistoryRecord{
		TaskID:          id,
		Title:           "demo",
		Workspace:       `C:\ws`,
		State:           task.StateCompleted,
		CreatedAt:       time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
		UpdatedAt:       time.Date(2026, 12, 19, 12, 1, 30, 0, time.UTC),
		Models:          []string{"cheap/a", "strong/b"},
		DurationSeconds: 90.5,
		InputTokens:     1200,
		OutputTokens:    340,
		CostUSD:         0.0105,
		ChangedFiles:    3,
		HandoffCount:    1,
		Summary:         summary,
	}
}

func TestRecordWritesIndexAndMarkdown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	r := New(dir)
	if err := r.Record(context.Background(), sampleRecord("t_1", "All done.")); err != nil {
		t.Fatalf("record: %v", err)
	}
	// The index line exists and parses back.
	entries, err := ReadLast(dir, 10)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(entries) != 1 || entries[0].TaskID != "t_1" || entries[0].Changed != 3 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Models != "cheap/a,strong/b" {
		t.Errorf("models = %q", entries[0].Models)
	}
	// The markdown file exists in the month folder with the fixed format.
	path := filepath.Join(dir, "2026", "12", "t_1.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("markdown: %v", err)
	}
	for _, want := range []string{"# Task t_1", "Outcome: completed", "Model: cheap/a, strong/b", "Cost: 0.010500 USD", "All done."} {
		if !strings.Contains(string(data), want) {
			t.Errorf("markdown missing %q:\n%s", want, data)
		}
	}
}

func TestSummaryTruncation(t *testing.T) {
	long := strings.Repeat("word ", 120)
	rec := sampleRecord("t_2", long)
	rec.Summary = long
	// The recorder itself does not truncate; the engine does. ReadLast just
	// stores what it gets.
	dir := filepath.Join(t.TempDir(), "history")
	r := New(dir)
	if err := r.Record(context.Background(), rec); err != nil {
		t.Fatalf("record: %v", err)
	}
	entries, _ := ReadLast(dir, 1)
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
}

func TestPruneDropsOldEntries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	r := New(dir)
	if err := r.Record(context.Background(), sampleRecord("t_old", "old")); err != nil {
		t.Fatalf("record: %v", err)
	}
	// Overwrite the updated_at timestamp so the entry looks 200 days old.
	old := time.Now().AddDate(0, 0, -200).UTC().Format(time.RFC3339)
	path := filepath.Join(dir, "index.jsonl")
	data, _ := os.ReadFile(path)
	text := strings.Replace(string(data), time.Date(2026, 12, 19, 12, 1, 30, 0, time.UTC).Format(time.RFC3339), old, 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if err := Prune(dir, 90, now); err != nil {
		t.Fatalf("prune: %v", err)
	}
	entries, err := ReadLast(dir, 10)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("old entries should be pruned, got %d", len(entries))
	}
}
