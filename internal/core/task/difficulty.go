package task

import "fmt"

// Difficulty says how demanding a task is.
type Difficulty string

// The difficulty levels, from least to most demanding.
const (
	// DifficultyTrivial is a one-step task with an obvious solution.
	DifficultyTrivial Difficulty = "trivial"
	// DifficultyEasy is a small task a cheap model handles well.
	DifficultyEasy Difficulty = "easy"
	// DifficultyMedium needs several steps or moderate reasoning.
	DifficultyMedium Difficulty = "medium"
	// DifficultyHard needs strong reasoning or broad changes.
	DifficultyHard Difficulty = "hard"
	// DifficultyCritical is the most demanding tier.
	DifficultyCritical Difficulty = "critical"
)

// difficultyRank orders difficulties from easiest to hardest.
var difficultyRank = map[Difficulty]int{
	DifficultyTrivial:  0,
	DifficultyEasy:     1,
	DifficultyMedium:   2,
	DifficultyHard:     3,
	DifficultyCritical: 4,
}

// Rank returns the position of the difficulty in the scale, lowest first.
func (d Difficulty) Rank() (int, error) {
	rank, ok := difficultyRank[d]
	if !ok {
		return 0, fmt.Errorf("%w: unknown difficulty %q", ErrInvalidArgument, string(d))
	}
	return rank, nil
}

// Valid reports whether d is a known difficulty value.
func (d Difficulty) Valid() bool {
	_, ok := difficultyRank[d]
	return ok
}

// ParseDifficulty converts s into a Difficulty, rejecting unknown values.
func ParseDifficulty(s string) (Difficulty, error) {
	d := Difficulty(s)
	if !d.Valid() {
		return "", fmt.Errorf("%w: unknown difficulty %q", ErrInvalidArgument, s)
	}
	return d, nil
}
