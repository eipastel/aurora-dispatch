package routing

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Estimator estimates how demanding a task is. The supervisor's hint is a
// hint, never an order.
type Estimator interface {
	// Estimate returns the router's own difficulty for the request.
	Estimate(req task.Request) task.Difficulty
}

// HeuristicEstimator estimates difficulty from the request text and shape
// without calling any model.
type HeuristicEstimator struct{}

// NewHeuristicEstimator returns the default difficulty estimator.
func NewHeuristicEstimator() HeuristicEstimator { return HeuristicEstimator{} }

// signals weight keyword families found in the instructions.
type signals struct {
	exploration int
	multiStep   int
	domain      int
	review      int
}

// Estimate implements Estimator with a deterministic heuristic: it weighs
// instruction size, requested outputs and keyword signals, then lets the
// supervisor's hint decide close calls and pull wider gaps one level.
func (HeuristicEstimator) Estimate(req task.Request) task.Difficulty {
	sig := scan(req.Instructions)
	score := 0
	score += sizeScore(len(req.Instructions))
	score += sig.exploration*2 + sig.multiStep*2 + sig.domain*2 + sig.review*3
	score += len(req.Outputs)
	score += len(req.Deliverables)
	if hint := hintScore(req.DifficultyHint); hint >= 0 {
		estimated := rankFromScore(score)
		hintRank := hint
		estRank, _ := estimated.Rank()
		// The text heuristic is crude, so on a close call (one level apart)
		// the supervisor's hint wins. A wider gap only moves the estimate one
		// level toward the hint.
		switch {
		case hintRank == estRank:
			return estimated
		case hintRank-estRank == 1 || estRank-hintRank == 1:
			return rankByLevel(hintRank)
		case hintRank > estRank:
			return rankByLevel(estRank + 1)
		default:
			return rankByLevel(estRank - 1)
		}
	}
	return rankFromScore(score)
}

// rankByLevel converts a 0..4 level into its difficulty.
func rankByLevel(level int) task.Difficulty {
	if level < 0 {
		level = 0
	}
	if level > 4 {
		level = 4
	}
	for d, rank := range map[task.Difficulty]int{
		task.DifficultyTrivial:  0,
		task.DifficultyEasy:     1,
		task.DifficultyMedium:   2,
		task.DifficultyHard:     3,
		task.DifficultyCritical: 4,
	} {
		if rank == level {
			return d
		}
	}
	return task.DifficultyMedium
}

// scan counts keyword signals in the instructions.
func scan(text string) signals {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var sig signals
	for _, w := range words {
		switch w {
		case "design", "architecture", "migrate", "migration", "refactor",
			"rewrite", "distributed", "concurrent", "security", "optimize",
			"performance", "scalable":
			sig.exploration++
		case "then", "after", "finally", "step", "steps", "phase", "first",
			"second", "third", "also", "additionally":
			sig.multiStep++
		case "database", "schema", "protocol", "parser", "compiler",
			"algorithm", "transaction", "authentication", "encryption":
			sig.domain++
		case "review", "audit", "verify", "prove", "test", "tests", "bug",
			"race", "leak":
			sig.review++
		}
	}
	return sig
}

// sizeScore scores instruction length in characters.
func sizeScore(n int) int {
	switch {
	case n <= 200:
		return 0
	case n <= 800:
		return 2
	case n <= 2000:
		return 4
	default:
		return 6
	}
}

// hintScore maps a hint to its rank, or -1 when absent or unknown.
func hintScore(hint string) int {
	if hint == "" {
		return -1
	}
	d, err := task.ParseDifficulty(hint)
	if err != nil {
		return -1
	}
	rank, rerr := d.Rank()
	if rerr != nil {
		return -1
	}
	return rank
}

// rankFromScore clamps a raw score into a difficulty.
func rankFromScore(score int) task.Difficulty {
	level := 0
	switch {
	case score >= 10:
		level = 4
	case score >= 7:
		level = 3
	case score >= 4:
		level = 2
	case score >= 2:
		level = 1
	}
	return rankToDifficulty(level)
}

// rankToDifficulty converts a 0..4 level into its difficulty.
func rankToDifficulty(level int) task.Difficulty {
	for d, rank := range map[task.Difficulty]int{
		task.DifficultyTrivial:  0,
		task.DifficultyEasy:     1,
		task.DifficultyMedium:   2,
		task.DifficultyHard:     3,
		task.DifficultyCritical: 4,
	} {
		if rank == level {
			return d
		}
	}
	return task.DifficultyMedium
}

// String renders the estimate for logs.
func (HeuristicEstimator) String() string { return "heuristic" }

// Describe renders a compact estimate explanation for tests and logs.
func Describe(d task.Difficulty, req task.Request) string {
	return fmt.Sprintf("estimate %s from %d chars, %d outputs", d, len(req.Instructions), len(req.Outputs))
}
