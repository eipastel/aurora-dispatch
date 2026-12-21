package history

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Other server processes append to the index, so an idle prune must not
// rewrite it.
func TestPruneLeavesAnUpToDateIndexUntouched(t *testing.T) {
	dir := t.TempDir()
	if err := New(dir).Record(context.Background(), sampleRecord("t_new", "new")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "index.jsonl")
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if err := Prune(dir, 90, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(past) {
		t.Fatalf("index was rewritten: %v %v", info.ModTime(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 { // index.jsonl and the year folder.
		t.Fatalf("entries = %v, %v", entries, err)
	}
}
