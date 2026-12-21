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
	// abandonedDetail is the error of a task whose server stopped.
	abandonedDetail = "the aurora-dispatch server process that ran this task stopped before finishing it"
)

// observation is the last heartbeat seen of another process's run.
type observation struct {
	heartbeat string
	passes    int
}

// Maintain runs one maintenance pass over the state shared by every server
// process (ADR-0020): it fails the tasks of processes that stopped, removes
// their run directories and purges expired data. Call it periodically.
func (e *Engine) Maintain(ctx context.Context) error {
	e.maintMu.Lock()
	defer e.maintMu.Unlock()
	// Tasks are listed before runs: a run that disappears in between belongs
	// to a task whose final state abandon reads again.
	pending, err := e.pendingTasks(ctx)
	if err != nil {
		return fmt.Errorf("maintain: list tasks: %w", err)
	}
	runs, err := e.scratch.Runs()
	if err != nil {
		return fmt.Errorf("maintain: list runs: %w", err)
	}
	for _, id := range e.staleRuns(pending, runs) {
		if err := e.abandon(ctx, id); err != nil {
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
func (e *Engine) staleRuns(pending map[string]task.Task, runs []RunInfo) []string {
	old := func(at time.Time) bool { return e.now().Sub(at) > orphanAge }
	observed := make(map[string]observation, len(runs))
	var stale []string
	for _, run := range runs {
		t, open := pending[run.TaskID]
		delete(pending, run.TaskID)
		if run.Heartbeat == "" {
			if old(run.ModTime) && (!open || old(t.UpdatedAt)) {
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
		if old(t.UpdatedAt) {
			stale = append(stale, id)
		}
	}
	e.observed = observed
	return stale
}

// abandon removes the run of a stopped process and fails its task, unless the
// run is this process's own.
func (e *Engine) abandon(ctx context.Context, id string) error {
	if _, err := e.liveTask(id); err == nil {
		return nil
	}
	e.removeRun(id)
	t, err := e.store.Task(ctx, id)
	if errors.Is(err, task.ErrTaskNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if t.State.Final() {
		return nil
	}
	usage, err := e.store.TaskUsage(ctx, id)
	if err != nil {
		return err
	}
	// finalize reads the record again, so a final state is never overwritten.
	e.finalizeFailed(ctx, t, &attemptState{usage: usage}, abandonedDetail)
	return nil
}
