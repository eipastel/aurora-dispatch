package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/history"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/sqlite"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

func (e env) recordUsage(t *testing.T) {
	t.Helper()
	layout := platform.NewLayout(e.state)
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(layout.DatabaseFile())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	at := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	u := task.Usage{Model: "free/alpha", InputTokens: 11, OutputTokens: 5, Steps: 1}
	if err := store.AddUsage(context.Background(), "t_1", u, at); err != nil {
		t.Fatal(err)
	}
	err = history.New(layout.HistoryDir()).Record(context.Background(), core.HistoryRecord{
		TaskID: "t_1", State: "completed", CreatedAt: at, UpdatedAt: at,
		Models: []string{"free/alpha"}, InputTokens: 11, OutputTokens: 5, Summary: "did the thing",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUsageAndHistoryReports(t *testing.T) {
	e := newEnv(t)
	check := func(name string, command func([]string) error, want string, args ...string) {
		t.Helper()
		out, err := e.run(t, command, args...)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("%s: out = %q, err = %v, want %q", name, out, err, want)
		}
	}
	// Usage needs the state directory the server would have prepared.
	if err := platform.NewLayout(e.state).Prepare(); err != nil {
		t.Fatal(err)
	}
	check("no usage", Usage, "no usage recorded")
	check("no history", History, "no task history yet")
	e.recordUsage(t)
	check("totals", Usage, "free/alpha\tin=11 out=5")
	check("by day", Usage, "2026-03-04\tin=11")
	check("filter", Usage, "model filter: free/alpha", "--model", "free/alpha")
	check("window", Usage, "no usage recorded", "--since", "2027-01-01T00:00:00Z")
	check("history", History, "did the thing", "--last", "1")
	for _, args := range [][]string{{"--since", "yesterday"}, {"--until", "x"}} {
		if _, err := e.run(t, Usage, args...); err == nil {
			t.Errorf("usage %v: want an error", args)
		}
	}
	if _, err := e.run(t, History, "--last", "many"); err == nil {
		t.Error("history --last many: want an error")
	}
}
