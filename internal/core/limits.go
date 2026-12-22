package core

import (
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/routing"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// defaultLimitRetry is how long a task avoids a model that hit its limit
// when no cooldown is configured, so the retries never spin.
const defaultLimitRetry = 5 * time.Minute

// exclusion keeps one task away from a model that hit its limit.
type exclusion struct {
	// until is when the model may be tried again regardless of reports.
	until time.Time
	// seenLimited records that the model was reported unable to run, so a
	// later available report means its quota is back.
	seenLimited bool
	// stalled keeps the model out for the rest of the task: every retry of a
	// hung worker costs the whole stall timeout.
	stalled bool
}

// exclusions are the models one task is avoiding, by id.
type exclusions map[string]exclusion

// refresh drops the exclusions that ended: by time, or because the model is
// reported available again.
func (x exclusions) refresh(models []routing.ModelInfo, now time.Time) {
	status := make(map[string]routing.ModelStatus, len(models))
	for _, m := range models {
		status[m.ID] = m.Status
	}
	for id, ex := range x {
		available := status[id] == routing.ModelAvailable
		switch {
		case ex.stalled:
		case !now.Before(ex.until), available && ex.seenLimited:
			delete(x, id)
		case !available:
			ex.seenLimited = true
			x[id] = ex
		}
	}
}

// ids returns the excluded models in the shape the router takes.
func (x exclusions) ids() map[string]bool {
	ids := make(map[string]bool, len(x))
	for id := range x {
		ids[id] = true
	}
	return ids
}

// exclude keeps the task away from a model that just hit its limit. A limit
// of a single key is not one of the model, so it is retried at once.
func (e *Engine) exclude(ctx context.Context, x exclusions, model string, outcome Outcome) {
	if outcome.RetrySameModel {
		return
	}
	retry := e.cfg.LimitCooldown
	if outcome.AccountLimit && e.cfg.AccountLimitCooldown > 0 {
		retry = e.cfg.AccountLimitCooldown
	}
	if retry <= 0 {
		retry = defaultLimitRetry
	}
	x[model] = exclusion{until: e.now().Add(retry)}
	models, err := e.cat.snapshot(ctx, e.now())
	if err != nil {
		e.logger.Error("read model status after a limit", "model", model, "error", err)
		return
	}
	x.refresh(models, e.now())
}

// pickModel selects the model for the next attempt.
func (e *Engine) pickModel(ctx context.Context, t task.Task, excluded exclusions) (string, error) {
	models, err := e.cat.snapshot(ctx, e.now())
	if err != nil {
		return "", err
	}
	excluded.refresh(models, e.now())
	chosen, err := choose(models, t, excluded)
	if err != nil {
		return "", err
	}
	return chosen.ID, nil
}

// choose applies the routing rules of one task. A forced model is not run
// while its account is capped or while the task avoids it: the task waits
// for it, or moves to another model when switching is allowed.
func choose(models []routing.ModelInfo, t task.Task, excluded exclusions) (routing.ModelInfo, error) {
	avoid := excluded.ids()
	chosen, err := routing.Select(models, t.EstimatedDifficulty, t.ForcedModel, avoid)
	if err != nil || t.ForcedModel == "" || (chosen.Status != routing.ModelCapped && !avoid[chosen.ID]) {
		return chosen, err
	}
	if !t.AllowModelSwitch {
		return routing.ModelInfo{}, fmt.Errorf("%w: %s cannot run yet", routing.ErrNoModel, chosen.ID)
	}
	return routing.Select(models, t.EstimatedDifficulty, "", avoid)
}

// selectable reports whether a wait can end: the router must be able to
// pick a model, and a forced model that may not switch must additionally be
// reported available again.
func selectable(models []routing.ModelInfo, t task.Task, excluded exclusions) bool {
	chosen, err := choose(models, t, excluded)
	if err != nil {
		return false
	}
	if t.ForcedModel != "" && !t.AllowModelSwitch {
		return chosen.Status == routing.ModelAvailable
	}
	return true
}
