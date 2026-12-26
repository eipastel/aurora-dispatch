package routing

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// Estimator estimates how demanding a task is.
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

// Estimate implements Estimator. The supervisor's hint decides: it read the
// task, while the heuristic only sees its shape and English keywords. Without
// a hint it weighs instruction size, listed steps, requested outputs and
// keyword signals, and never goes below medium: a short text, one in another
// language or one that only points at a file with the real task says nothing
// about how hard the task is.
func (HeuristicEstimator) Estimate(req task.Request) task.Difficulty {
	if hint, err := task.ParseDifficulty(req.DifficultyHint); err == nil && req.DifficultyHint != "" {
		return hint
	}
	sig := scan(req.Instructions)
	score := 0
	score += sizeScore(len(req.Instructions))
	score += sig.exploration*2 + sig.multiStep*2 + sig.domain*2 + sig.review*3
	score += min(listedSteps(req.Instructions)/2, 3)
	score += len(req.Outputs)
	score += len(req.Deliverables)
	return rankFromScore(score)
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

// listItem matches a line that starts like a list entry, in any language.
var listItem = regexp.MustCompile(`(?m)^\s*(?:[-*•]|\(?\w{1,2}[.)])\s+\S`)

// listedSteps counts the list entries of the instructions.
func listedSteps(text string) int { return len(listItem.FindAllStringIndex(text, -1)) }

// rankFromScore clamps a raw score into a difficulty, medium at least.
func rankFromScore(score int) task.Difficulty {
	level := 2
	switch {
	case score >= 10:
		level = 4
	case score >= 7:
		level = 3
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
