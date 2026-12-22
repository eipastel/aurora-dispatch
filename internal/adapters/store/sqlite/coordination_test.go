package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// openTwo opens one database twice, like two server processes.
func openTwo(t *testing.T) (*Store, *Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "aurora.db")
	var stores [2]*Store
	for i := range stores {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		stores[i] = s
	}
	return stores[0], stores[1]
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueueIsOneOrderAcrossConnections(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			s := a
			if i%2 == 1 {
				s = b
			}
			if err := s.JoinQueue(ctx, "p/m", fmt.Sprintf("t_%d", i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	seen := make(map[int]bool)
	for i := range 20 {
		ahead, err := a.QueueAhead(ctx, fmt.Sprintf("t_%d", i))
		must(t, err)
		seen[ahead] = true
	}
	if len(seen) != 20 || !seen[0] || !seen[19] {
		t.Errorf("positions = %v", seen)
	}
}

func TestRejoiningAQueueGoesLast(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	must(t, s.JoinQueue(ctx, "p/m", "t_1"))
	must(t, s.JoinQueue(ctx, "p/m", "t_2"))
	must(t, s.JoinQueue(ctx, "p/other", "t_3"))
	must(t, s.JoinQueue(ctx, "p/m", "t_1"))
	if ahead, err := s.QueueAhead(ctx, "t_1"); err != nil || ahead != 1 {
		t.Errorf("rejoined ahead = %d, %v", ahead, err)
	}
	must(t, s.LeaveQueue(ctx, "t_2"))
	if sizes, err := s.QueueSizes(ctx); err != nil || sizes["p/m"] != 1 || sizes["p/other"] != 1 {
		t.Errorf("sizes = %v, %v", sizes, err)
	}
}

func TestRestsAndCancelRequestsReachTheOtherConnection(t *testing.T) {
	ctx := context.Background()
	a, b := openTwo(t)
	now := time.Now()
	must(t, a.RestModels(ctx, []string{"p/m", "p/n"}, now.Add(time.Minute)))
	must(t, a.RestModels(ctx, []string{"p/old"}, now.Add(-time.Minute)))
	if resting, err := b.RestingModels(ctx, now); err != nil || len(resting) != 2 || !resting["p/m"].Equal(now.Add(time.Minute)) {
		t.Errorf("resting = %v, %v", resting, err)
	}
	must(t, b.WakeModels(ctx))
	if resting, err := a.RestingModels(ctx, now); err != nil || len(resting) != 0 {
		t.Errorf("after wake = %v, %v", resting, err)
	}

	must(t, a.PutTask(ctx, task.Task{ID: "t_done", State: task.StateCompleted}))
	must(t, a.PutTask(ctx, task.Task{ID: "t_run", State: task.StateRunning}))
	for _, id := range []string{"t_done", "t_run", "t_run"} {
		must(t, a.RequestCancel(ctx, id))
		must(t, a.JoinQueue(ctx, "p/m", id))
	}
	if asked, err := b.CancelRequests(ctx); err != nil || len(asked) != 1 || !asked["t_run"] {
		t.Errorf("cancel requests = %v, %v", asked, err)
	}
	must(t, b.PurgeExpired(ctx, now))
	if sizes, err := a.QueueSizes(ctx); err != nil || sizes["p/m"] != 1 {
		t.Errorf("a finished task still holds its place: %v, %v", sizes, err)
	}
}

func TestTrackRecords(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	for i, tk := range []task.Task{
		{State: task.StateCompleted, UpdatedAt: now},
		{State: task.StateFailed, UpdatedAt: now, Error: "tests fail"},
		{State: task.StateFailed, UpdatedAt: now, Error: "server gone"},
		{State: task.StateFailed, UpdatedAt: now.Add(-48 * time.Hour)},
		{State: task.StateCancelled, UpdatedAt: now},
		{State: task.StateRunning, UpdatedAt: now},
	} {
		tk.ID, tk.Model, tk.EstimatedDifficulty = fmt.Sprintf("t_%d", i), "p/m", task.DifficultyHard
		must(t, s.PutTask(ctx, tk))
	}
	records, err := s.TrackRecords(ctx, now.Add(-24*time.Hour), "server gone")
	want := routing.TrackRecord{Completed: 1, Failed: 1}
	if err != nil || len(records) != 1 || records["p/m"][task.DifficultyHard] != want {
		t.Errorf("records = %v, %v", records, err)
	}
}

func TestRecentTasks(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	for i, state := range []task.State{task.StateCompleted, task.StateFailed, task.StateCompleted, task.StateCompleted} {
		must(t, s.PutTask(ctx, task.Task{ID: fmt.Sprintf("t_%d", i), State: state}))
	}
	got, total, err := s.RecentTasks(ctx, task.StateCompleted, 2)
	if err != nil || total != 3 || len(got) != 2 || got[0].ID != "t_3" || got[1].ID != "t_2" {
		t.Errorf("recent = %+v, %d, %v", got, total, err)
	}
}
