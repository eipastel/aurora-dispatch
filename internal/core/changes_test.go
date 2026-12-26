package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// fixedTracker finds the same changes after every run.
type fixedTracker struct {
	found         []task.FileChange
	begin, finish error
}

// Begin implements core.ChangeTracker.
func (f fixedTracker) Begin(context.Context, string) (func(context.Context) ([]task.FileChange, error), error) {
	if f.begin != nil {
		return nil, f.begin
	}
	return func(context.Context) ([]task.FileChange, error) { return f.found, f.finish }, nil
}

func TestTrackedChangesCompleteWhatTheWorkerReported(t *testing.T) {
	git := func(path string) task.FileChange {
		return task.FileChange{Path: path, Change: task.ChangeModified, Source: task.SourceGit}
	}
	for name, tt := range map[string]struct {
		tracker fixedTracker
		want    int
	}{
		"adds shell edits":      {fixedTracker{found: []task.FileChange{git("a.txt"), git("shell.txt")}}, 2},
		"cannot begin":          {fixedTracker{begin: errors.New("no")}, 1},
		"cannot read the state": {fixedTracker{finish: errors.New("no")}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testCfg()
			e := startEngine(t, cfg, memory.New(), runsDir(t),
				runnerfake.New(runnerfake.Script{Write: map[string]string{"a.txt": "1"}}),
				fake.New(fake.Simple("cheap/a", "trivial", "easy")), core.WithChangeTracker(tt.tracker))
			tk := submit(t, e, nil)
			if got := waitDone(t, e, tk.ID); got.State != task.StateCompleted {
				t.Fatalf("state = %s (%s)", got.State, got.Error)
			}
			bundle, err := e.Result(context.Background(), tk.ID)
			if err != nil || len(bundle.FilesChanged) != tt.want {
				t.Fatalf("files = %+v, %v; want %d", bundle.FilesChanged, err, tt.want)
			}
			if first := bundle.FilesChanged[0]; first.Path != "a.txt" || first.Source != "" {
				t.Errorf("the worker's own report was replaced: %+v", first)
			}
		})
	}
}
