package memory

import (
	"context"
	"slices"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// sharedState is what engines over one memory store tell each other.
type sharedState struct {
	queues  map[string][]string // model to task ids, in order.
	rests   map[string]time.Time
	cancels map[string]bool
}

func newSharedState() sharedState {
	return sharedState{queues: map[string][]string{}, rests: map[string]time.Time{}, cancels: map[string]bool{}}
}

// leave takes a task out of its queue. The caller holds the store lock.
func (st *sharedState) leave(taskID string) {
	for model, ids := range st.queues {
		if i := slices.Index(ids, taskID); i >= 0 {
			st.queues[model] = slices.Delete(ids, i, i+1)
		}
	}
}

// JoinQueue puts a task at the end of a model's queue.
func (s *Store) JoinQueue(ctx context.Context, model, taskID string) error {
	return s.locked(ctx, func() {
		s.shared.leave(taskID)
		s.shared.queues[model] = append(s.shared.queues[model], taskID)
	})
}

// QueueAhead counts the tasks that joined the same queue earlier.
func (s *Store) QueueAhead(ctx context.Context, taskID string) (int, error) {
	ahead := 0
	err := s.locked(ctx, func() {
		for _, ids := range s.shared.queues {
			ahead = max(ahead, slices.Index(ids, taskID))
		}
	})
	return ahead, err
}

// LeaveQueue takes the task out of its queue.
func (s *Store) LeaveQueue(ctx context.Context, taskID string) error {
	return s.locked(ctx, func() { s.shared.leave(taskID) })
}

// QueueSizes counts the tasks in each model's queue.
func (s *Store) QueueSizes(ctx context.Context) (map[string]int, error) {
	sizes := make(map[string]int)
	err := s.locked(ctx, func() {
		for model, ids := range s.shared.queues {
			sizes[model] = len(ids)
		}
	})
	return sizes, err
}

// RestModels makes every task skip the models until the given time.
func (s *Store) RestModels(ctx context.Context, models []string, until time.Time) error {
	return s.locked(ctx, func() {
		for _, model := range models {
			s.shared.rests[model] = until
		}
	})
}

// RestingModels returns the models that rest past now, and until when.
func (s *Store) RestingModels(ctx context.Context, now time.Time) (map[string]time.Time, error) {
	resting := make(map[string]time.Time)
	err := s.locked(ctx, func() {
		for model, until := range s.shared.rests {
			if until.After(now) {
				resting[model] = until
			}
		}
	})
	return resting, err
}

// WakeModels ends every rest.
func (s *Store) WakeModels(ctx context.Context) error {
	return s.locked(ctx, func() { clear(s.shared.rests) })
}

// RequestCancel asks the process running the task to stop it.
func (s *Store) RequestCancel(ctx context.Context, taskID string) error {
	return s.locked(ctx, func() { s.shared.cancels[taskID] = true })
}

// CancelRequests returns the tasks asked to stop that are not final.
func (s *Store) CancelRequests(ctx context.Context) (map[string]bool, error) {
	requested := make(map[string]bool)
	err := s.locked(ctx, func() {
		for id := range s.shared.cancels {
			if !s.tasks[id].State.Final() {
				requested[id] = true
			}
		}
	})
	return requested, err
}

// ReplaceTask stores t only while the stored state is still from.
func (s *Store) ReplaceTask(ctx context.Context, t task.Task, from task.State) (bool, error) {
	replaced := false
	err := s.locked(ctx, func() {
		if stored, ok := s.tasks[t.ID]; ok && stored.State == from {
			s.tasks[t.ID] = t
			replaced = true
		}
	})
	return replaced, err
}

// TrackRecords counts the tasks that completed and failed since a time.
func (s *Store) TrackRecords(ctx context.Context, since time.Time, ignoreError string) (map[string]map[task.Difficulty]routing.TrackRecord, error) {
	records := make(map[string]map[task.Difficulty]routing.TrackRecord)
	err := s.locked(ctx, func() {
		for _, t := range s.tasks {
			if t.UpdatedAt.Before(since) || (t.State != task.StateCompleted && t.State != task.StateFailed) ||
				t.Error == ignoreError {
				continue
			}
			if records[t.Model] == nil {
				records[t.Model] = make(map[task.Difficulty]routing.TrackRecord)
			}
			r := records[t.Model][t.EstimatedDifficulty]
			if t.State == task.StateCompleted {
				r.Completed++
			} else {
				r.Failed++
			}
			records[t.Model][t.EstimatedDifficulty] = r
		}
	})
	return records, err
}

// locked runs f with the store locked, unless ctx ended.
func (s *Store) locked(ctx context.Context, f func()) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
	return nil
}
