package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

const (
	// stalePasses is how many maintenance passes must see the same heartbeat
	// before its owner is considered gone. Counting passes instead of
	// comparing clocks keeps a machine that slept from killing live tasks.
	stalePasses = 4
	// orphanAge judges runs and tasks that have no heartbeat at all.
	orphanAge = 24 * time.Hour
	// cancelledOrphanAge replaces orphanAge for a task somebody asked to
	// cancel. It is the default time limit of a worker run, so a live run of
	// an older version has ended by then.
	cancelledOrphanAge = time.Hour
	// abandonedDetail is the error older versions gave a task whose server
	// stopped, when they still marked it failed.
	abandonedDetail = "the aurora-dispatch server process that ran this task stopped before finishing it"
)

// observation is the last heartbeat seen of another process's run.
type observation struct {
	heartbeat string
	passes    int
}

// Maintain runs one maintenance pass over the state shared by every server
// process (ADR-0020): it interrupts the tasks of processes that stopped,
// removes their run directories and purges expired data. Call it periodically.
func (e *Engine) Maintain(ctx context.Context) error {
	e.maintMu.Lock()
	defer e.maintMu.Unlock()
	// Tasks are listed before runs: a run that disappears in between belongs
	// to a task whose final state abandon reads again.
	pending, err := e.pendingTasks(ctx)
	if err != nil {
		return fmt.Errorf("maintain: list tasks: %w", err)
	}
	cancelled, err := e.store.CancelRequests(ctx)
	if err != nil {
		return fmt.Errorf("maintain: list cancel requests: %w", err)
	}
	runs, err := e.scratch.Runs()
	if err != nil {
		return fmt.Errorf("maintain: list runs: %w", err)
	}
	for _, id := range e.staleRuns(pending, runs, cancelled) {
		if err := e.abandon(ctx, id, cancelled[id]); err != nil {
			e.logger.Error("abandon stale task", "task", id, "error", err)
		}
	}
	if err := e.store.PurgeExpired(ctx, e.now()); err != nil {
		return fmt.Errorf("maintain: purge: %w", err)
	}
	return nil
}

// pendingTasks returns the tasks that are not final, by id. The finished ones
// pile up over time, so they are never loaded by a pass.
func (e *Engine) pendingTasks(ctx context.Context) (map[string]task.Task, error) {
	pending := make(map[string]task.Task)
	for _, state := range []task.State{task.StateQueued, task.StateRunning, task.StatePausedByLimit} {
		tasks, err := e.store.Tasks(ctx, state)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			pending[t.ID] = t
		}
	}
	return pending, nil
}

// staleRuns returns the ids of the runs and tasks nobody is working on. It
// consumes pending.
func (e *Engine) staleRuns(pending map[string]task.Task, runs []RunInfo, cancelled map[string]bool) []string {
	old := func(id string, at time.Time) bool {
		if cancelled[id] {
			return e.now().Sub(at) > cancelledOrphanAge
		}
		return e.now().Sub(at) > orphanAge
	}
	observed := make(map[string]observation, len(runs))
	var stale []string
	for _, run := range runs {
		t, open := pending[run.TaskID]
		delete(pending, run.TaskID)
		if run.Heartbeat == "" {
			if old(run.TaskID, run.ModTime) && (!open || old(run.TaskID, t.UpdatedAt)) {
				stale = append(stale, run.TaskID)
			}
			continue
		}
		seen := e.observed[run.TaskID]
		if seen.heartbeat != run.Heartbeat {
			seen = observation{heartbeat: run.Heartbeat}
		}
		seen.passes++
		observed[run.TaskID] = seen
		if seen.passes >= stalePasses {
			stale = append(stale, run.TaskID)
		}
	}
	for id, t := range pending {
		if old(id, t.UpdatedAt) {
			stale = append(stale, id)
		}
	}
	e.observed = observed
	return stale
}

// abandon removes the run of a stopped process and interrupts its task, or
// cancels it when somebody asked to, unless the run is this process's own.
func (e *Engine) abandon(ctx context.Context, id string, cancelled bool) error {
	if _, ok := e.liveTask(id); ok {
		return nil
	}
	t, err := e.store.Task(ctx, id)
	if errors.Is(err, task.ErrTaskNotFound) || (err == nil && t.State.Final()) {
		e.removeRun(id)
		return nil
	}
	if err != nil {
		return err
	}
	st, err := e.earlierAttempts(ctx, id)
	if err != nil {
		return err
	}
	// finalize reads the record again, so a final state is never overwritten.
	if cancelled {
		e.finalizeCancelled(ctx, t, st)
		return nil
	}
	e.finalizeInterrupted(ctx, t, st, interruptedDetail)
	return nil
}
