package core

import "time"

// defaultHeartbeatInterval is how often live runs are refreshed (ADR-0020).
const defaultHeartbeatInterval = 30 * time.Second

// startHeartbeat launches the goroutine that keeps the run directories of
// this process's tasks alive and stops the tasks other processes asked to
// cancel. Shutdown stops it and waits for it.
func (e *Engine) startHeartbeat() {
	interval := e.cfg.HeartbeatInterval
	if interval <= 0 {
		interval = defaultHeartbeatInterval
	}
	e.beatStop, e.beatDone = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(e.beatDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		cancels := time.NewTicker(cancelPollInterval)
		defer cancels.Stop()
		for {
			select {
			case <-e.beatStop:
				return
			case <-ticker.C:
				for _, id := range e.liveIDs() {
					e.beat(id)
				}
			case <-cancels.C:
				e.obeyCancelRequests()
			}
		}
	}()
}

// stopHeartbeat ends the heartbeat goroutine. It is safe to call twice.
func (e *Engine) stopHeartbeat() {
	e.stopBeat.Do(func() { close(e.beatStop) })
	<-e.beatDone
}

// beat refreshes the heartbeat of one run.
func (e *Engine) beat(id string) {
	e.runsMu.Lock()
	defer e.runsMu.Unlock()
	if err := e.scratch.Beat(id); err != nil {
		e.logger.Warn("heartbeat failed", "task", id, "error", err)
	}
}

// removeRun deletes a run directory, never while a heartbeat writes into it.
func (e *Engine) removeRun(id string) {
	e.runsMu.Lock()
	defer e.runsMu.Unlock()
	if err := e.scratch.Cleanup(id); err != nil {
		e.logger.Error("scratch cleanup failed", "task", id, "error", err)
	}
}

// Idle reports whether this process has no task queued, running or paused.
func (e *Engine) Idle() bool { return len(e.liveIDs()) == 0 }

// liveIDs returns the ids of the tasks this process is running.
func (e *Engine) liveIDs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	ids := make([]string, 0, len(e.live))
	for id := range e.live {
		ids = append(ids, id)
	}
	return ids
}
