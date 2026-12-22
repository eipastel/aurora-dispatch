// Package memory implements the core store port in process memory. It is
// the store of tests and of the -store memory mode.
package memory

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Store keeps tasks, checkpoints, result bundles and the usage ledger in
// memory. Like a database, it refuses calls whose context ended.
type Store struct {
	mu          sync.Mutex
	tasks       map[string]task.Task
	checkpoints map[string][]task.Checkpoint
	results     map[string]resultRecord
	usage       []usageRecord
	order       []string
	shared      sharedState
}

// resultRecord is a bundle with its retention deadline.
type resultRecord struct {
	bundle      task.ResultBundle
	retainUntil time.Time
}

// usageRecord is one append-only ledger row.
type usageRecord struct {
	taskID string
	usage  task.Usage
	at     time.Time
}

// New returns an empty in-memory store.
func New() *Store {
	return &Store{
		tasks:       make(map[string]task.Task),
		checkpoints: make(map[string][]task.Checkpoint),
		results:     make(map[string]resultRecord),
		shared:      newSharedState(),
	}
}

// PutTask creates or replaces the task record.
func (s *Store) PutTask(ctx context.Context, t task.Task) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[t.ID]; !ok {
		s.order = append(s.order, t.ID)
	}
	s.tasks[t.ID] = t
	return nil
}

// Task returns one task by id.
func (s *Store) Task(ctx context.Context, id string) (task.Task, error) {
	if ctx.Err() != nil {
		return task.Task{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return task.Task{}, fmt.Errorf("%w: %s", task.ErrTaskNotFound, id)
	}
	return t, nil
}

// Tasks returns all tasks, optionally filtered by state, in submission
// order.
func (s *Store) Tasks(ctx context.Context, state task.State) ([]task.Task, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]task.Task, 0, len(s.order))
	for _, id := range s.order {
		t := s.tasks[id]
		if state != "" && t.State != state {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// RecentTasks returns the last limit submitted tasks, newest first, and how
// many match the filter.
func (s *Store) RecentTasks(ctx context.Context, state task.State, limit int) ([]task.Task, int, error) {
	tasks, err := s.Tasks(ctx, state)
	if err != nil {
		return nil, 0, err
	}
	total := len(tasks)
	slices.Reverse(tasks)
	return tasks[:min(limit, total)], total, nil
}

// PutCheckpoint records a checkpoint for the task.
func (s *Store) PutCheckpoint(ctx context.Context, taskID string, cp task.Checkpoint) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[taskID]; !ok {
		return fmt.Errorf("%w: %s", task.ErrTaskNotFound, taskID)
	}
	s.checkpoints[taskID] = append(s.checkpoints[taskID], cp)
	return nil
}

// LatestCheckpoint returns the most recent checkpoint, if any.
func (s *Store) LatestCheckpoint(ctx context.Context, taskID string) (task.Checkpoint, bool, error) {
	if ctx.Err() != nil {
		return task.Checkpoint{}, false, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.checkpoints[taskID]
	if len(list) == 0 {
		return task.Checkpoint{}, false, nil
	}
	return list[len(list)-1], true, nil
}

// PutResult stores the result bundle with its retention deadline.
func (s *Store) PutResult(ctx context.Context, taskID string, bundle task.ResultBundle, retainUntil time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[taskID] = resultRecord{bundle: bundle, retainUntil: retainUntil}
	return nil
}

// Result returns the stored bundle, false when absent or expired.
func (s *Store) Result(ctx context.Context, taskID string) (task.ResultBundle, bool, error) {
	if ctx.Err() != nil {
		return task.ResultBundle{}, false, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.results[taskID]
	if !ok || time.Now().After(record.retainUntil) {
		return task.ResultBundle{}, false, nil
	}
	return record.bundle, true, nil
}

// AddUsage appends one usage entry to the append-only ledger.
func (s *Store) AddUsage(ctx context.Context, taskID string, u task.Usage, at time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usage = append(s.usage, usageRecord{taskID: taskID, usage: u, at: at})
	return nil
}

// TaskUsage returns every recorded usage entry of one task.
func (s *Store) TaskUsage(ctx context.Context, taskID string) ([]task.Usage, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []task.Usage
	for _, r := range s.usage {
		if r.taskID == taskID {
			out = append(out, r.usage)
		}
	}
	return out, nil
}

// UsageTotals aggregates the ledger, filtered and grouped. Nil bounds mean
// unbounded.
func (s *Store) UsageTotals(ctx context.Context, from, to *time.Time, model string) (core.UsageTotals, error) {
	if ctx.Err() != nil {
		return core.UsageTotals{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	totals := core.UsageTotals{ByModel: []task.Usage{}, ByDay: []core.DayUsage{}}
	byModel := map[string]*task.Usage{}
	byDay := map[string]*task.Usage{}
	for _, r := range s.usage {
		if from != nil && r.at.Before(*from) {
			continue
		}
		if to != nil && r.at.After(*to) {
			continue
		}
		if model != "" && r.usage.Model != model {
			continue
		}
		aggregateInto(byModel, r.usage.Model, r.usage)
		day := r.at.UTC().Format("2006-01-02")
		aggregateInto(byDay, day, r.usage)
	}
	for _, m := range sortedKeys(byModel) {
		u := *byModel[m]
		u.Model = m
		totals.ByModel = append(totals.ByModel, u)
	}
	for _, day := range sortedKeys(byDay) {
		u := *byDay[day]
		u.Model = ""
		totals.ByDay = append(totals.ByDay, core.DayUsage{Date: day, Usage: u})
	}
	return totals, nil
}

// aggregateInto accumulates usage into the bucket for key, creating it.
func aggregateInto(buckets map[string]*task.Usage, key string, u task.Usage) {
	agg, ok := buckets[key]
	if !ok {
		agg = &task.Usage{}
		buckets[key] = agg
	}
	agg.Add(u)
}

// sortedKeys returns the sorted keys of a map.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// PurgeExpired deletes expired result bundles and what finished tasks left
// behind.
func (s *Store) PurgeExpired(ctx context.Context, now time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, record := range s.results {
		if now.After(record.retainUntil) {
			delete(s.results, id)
		}
	}
	for id := range s.checkpoints {
		state := s.tasks[id].State
		_, kept := s.results[id]
		if state.Final() && (state != task.StateInterrupted || !kept) {
			delete(s.checkpoints, id)
		}
	}
	for id, t := range s.tasks {
		if t.State.Final() {
			s.shared.leave(id)
			delete(s.shared.cancels, id)
		}
	}
	return nil
}

// Close releases resources; nothing to release in memory.
func (s *Store) Close() error { return nil }
