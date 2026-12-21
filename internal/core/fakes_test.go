package core_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	runnerfake "github.com/eipastel/aurora-dispatch/internal/adapters/runner/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// historyFake keeps the history records in memory.
type historyFake struct {
	mu      sync.Mutex
	records []core.HistoryRecord
}

// Record implements core.HistoryRecorder; like a real writer it refuses a
// cancelled context.
func (h *historyFake) Record(ctx context.Context, r core.HistoryRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}

func (h *historyFake) all() []core.HistoryRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]core.HistoryRecord(nil), h.records...)
}

// stepClock is a clock tests move by hand.
type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now returns the current fake time.
func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward.
func (c *stepClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// newEngineWith is newEngine with a history recorder.
func newEngineWith(t *testing.T, recorder core.HistoryRecorder, scripts ...runnerfake.Script) (*core.Engine, *runnerfake.Runner, string) {
	t.Helper()
	provider := fake.New(fake.Simple("cheap/a", "trivial", "easy"), fake.Simple("strong/b", "medium", "critical"))
	runner := runnerfake.New(scripts...)
	base := runsDir(t)
	return startEngine(t, testCfg(), memory.New(), base, runner, provider, core.WithHistory(recorder)), runner, base
}

// orderStore reports a final state published before its result bundle.
type orderStore struct {
	core.Store
	t *testing.T
}

// PutTask implements core.Store.
func (s orderStore) PutTask(ctx context.Context, tk task.Task) error {
	if tk.State.Final() {
		if _, ok, err := s.Result(ctx, tk.ID); err != nil || !ok {
			s.t.Errorf("%s is %s before its result is stored (%v)", tk.ID, tk.State, err)
		}
	}
	return s.Store.PutTask(ctx, tk)
}

// stoppedRunner is a worker that runs until cancelled and then reports what
// it consumed.
type stoppedRunner struct{}

// Run implements core.Runner.
func (stoppedRunner) Run(ctx context.Context, _ core.RunnerSpec) (core.Outcome, error) {
	<-ctx.Done()
	return core.Outcome{Status: core.OutcomeFailed, Usage: task.Usage{InputTokens: 7}}, nil
}
