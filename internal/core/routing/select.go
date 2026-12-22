package routing

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Selection errors callers branch on.
var (
	// ErrNoModel means no configured model can take the task now.
	ErrNoModel = errors.New("routing: no available model for the task")
	// ErrUnknownModel means the requested model id is not configured.
	ErrUnknownModel = errors.New("routing: model not configured")
)

// Select picks the model for a task.
//
// A forced model always wins: it must be configured, and when it cannot run
// now the caller decides what to do (switch or wait). Without a forced model
// the selector prefers, in order: configured models whose difficulty range
// covers the estimate (config order is the preference order, except that
// models that mostly failed tasks this hard lately come last), then the
// model whose range is nearest: the strongest when the task is above every
// range, the easiest when it is below every range. Models in excluded are skipped, so handoffs
// never retry a model that just hit its limit. Manual models are never
// picked unless forced.
func Select(models []ModelInfo, difficulty task.Difficulty, forced string, excluded map[string]bool) (ModelInfo, error) {
	if forced != "" {
		for _, m := range models {
			if m.ID == forced {
				return m, nil
			}
		}
		return ModelInfo{}, fmt.Errorf("%w: %s", ErrUnknownModel, forced)
	}
	estRank, err := difficulty.Rank()
	if err != nil {
		return ModelInfo{}, err
	}
	candidates := usable(models, excluded)
	if len(candidates) == 0 {
		return ModelInfo{}, ErrNoModel
	}
	if m, ok := covering(candidates, difficulty, estRank); ok {
		return m, nil
	}
	return nearest(candidates, estRank), nil
}

// usable filters out manual and disabled models and excluded ids.
func usable(models []ModelInfo, excluded map[string]bool) []ModelInfo {
	var out []ModelInfo
	for _, m := range models {
		if m.Manual || excluded[m.ID] {
			continue
		}
		if m.Status == ModelLimited || m.Status == ModelUnavailable || m.Status == ModelCapped || m.Status == ModelChecking {
			continue
		}
		out = append(out, m)
	}
	return out
}

// covering returns the first candidate whose range contains the estimate,
// passing over the ones that mostly failed tasks of that difficulty lately
// unless there is no other.
func covering(candidates []ModelInfo, difficulty task.Difficulty, estRank int) (ModelInfo, bool) {
	var fallback *ModelInfo
	for _, m := range candidates {
		minD, err1 := task.ParseDifficulty(m.DifficultyRange.Min)
		maxD, err2 := task.ParseDifficulty(m.DifficultyRange.Max)
		if err1 != nil || err2 != nil {
			continue
		}
		minRank, err1 := minD.Rank()
		maxRank, err2 := maxD.Rank()
		if err1 != nil || err2 != nil || minRank > maxRank {
			continue
		}
		if estRank < minRank || estRank > maxRank {
			continue
		}
		if !m.TrackRecords[difficulty].Unreliable() {
			return m, true
		}
		if fallback == nil {
			fallback = &m
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return ModelInfo{}, false
}

// nearest returns the candidate whose range is the fewest levels away. In a
// tie the one that takes harder tasks wins, then the configured order.
func nearest(candidates []ModelInfo, estRank int) ModelInfo {
	distance := func(m ModelInfo) int { return max(minRank(m)-estRank, estRank-maxRank(m), 0) }
	return slices.MinFunc(candidates, func(a, b ModelInfo) int {
		return cmp.Or(cmp.Compare(distance(a), distance(b)), cmp.Compare(maxRank(b), maxRank(a)))
	})
}

// maxRank parses the ceiling rank, treating malformed ranges as very high.
func maxRank(m ModelInfo) int {
	d, err := task.ParseDifficulty(m.DifficultyRange.Max)
	if err != nil {
		return 0
	}
	rank, rerr := d.Rank()
	if rerr != nil {
		return 0
	}
	return rank
}

// minRank parses the floor rank, treating malformed ranges as very low.
func minRank(m ModelInfo) int {
	d, err := task.ParseDifficulty(m.DifficultyRange.Min)
	if err != nil {
		return 0
	}
	rank, rerr := d.Rank()
	if rerr != nil {
		return 0
	}
	return rank
}
