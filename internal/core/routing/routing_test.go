package routing

import (
	"errors"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestSelectCovering(t *testing.T) {
	models := []ModelInfo{
		{ID: "cheap/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}},
		{ID: "strong/b", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "medium", Max: "critical"}},
	}
	tests := []struct {
		difficulty task.Difficulty
		want       string
	}{
		{task.DifficultyTrivial, "cheap/a"},
		{task.DifficultyEasy, "cheap/a"},
		{task.DifficultyMedium, "strong/b"},
		{task.DifficultyCritical, "strong/b"},
	}
	for _, tt := range tests {
		got, err := Select(models, tt.difficulty, "", nil)
		if err != nil {
			t.Fatalf("%s: %v", tt.difficulty, err)
		}
		if got.ID != tt.want {
			t.Errorf("%s: got %s, want %s", tt.difficulty, got.ID, tt.want)
		}
	}
}

func TestSelectPreferenceOrder(t *testing.T) {
	models := []ModelInfo{
		{ID: "first/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "medium"}},
		{ID: "second/b", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "critical"}},
	}
	got, err := Select(models, task.DifficultyMedium, "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != "first/a" {
		t.Errorf("got %s, want first/a (config order wins)", got.ID)
	}
}

func TestSelectAboveAndBelowRanges(t *testing.T) {
	models := []ModelInfo{
		{ID: "cheap/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}},
		{ID: "strong/b", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "easy", Max: "hard"}},
	}
	got, err := Select(models, task.DifficultyCritical, "", nil)
	if err != nil || got.ID != "strong/b" {
		t.Errorf("above ranges: got %s, %v; want strong/b", got.ID, err)
	}
	got, err = Select(models, task.DifficultyTrivial, "", nil)
	if err != nil || got.ID != "cheap/a" {
		t.Errorf("inside ranges: got %s, %v; want cheap/a", got.ID, err)
	}
}

func TestSelectForced(t *testing.T) {
	models := []ModelInfo{
		{ID: "cheap/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}},
		{ID: "strong/b", Status: ModelLimited, DifficultyRange: DifficultyRange{Min: "medium", Max: "critical"}},
	}
	got, err := Select(models, task.DifficultyTrivial, "strong/b", nil)
	if err != nil || got.ID != "strong/b" {
		t.Errorf("forced model must win even when limited: got %s, %v", got.ID, err)
	}
	if _, err := Select(models, task.DifficultyTrivial, "ghost/x", nil); !errors.Is(err, ErrUnknownModel) {
		t.Errorf("unknown forced model: got %v", err)
	}
}

func TestSelectExcludedAndUnavailable(t *testing.T) {
	models := []ModelInfo{
		{ID: "cheap/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}},
		{ID: "strong/b", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "medium", Max: "critical"}},
	}
	got, err := Select(models, task.DifficultyEasy, "", map[string]bool{"cheap/a": true})
	if err != nil || got.ID != "strong/b" {
		t.Errorf("excluded: got %s, %v; want strong/b", got.ID, err)
	}
	limited := []ModelInfo{
		{ID: "cheap/a", Status: ModelLimited, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}},
	}
	if _, err := Select(limited, task.DifficultyEasy, "", nil); !errors.Is(err, ErrNoModel) {
		t.Errorf("all limited: got %v, want ErrNoModel", err)
	}
}

func TestHeuristicEstimator(t *testing.T) {
	e := NewHeuristicEstimator()
	trivial := e.Estimate(task.Request{Instructions: "add two numbers"})
	if trivial != task.DifficultyTrivial {
		t.Errorf("simple task = %s, want trivial", trivial)
	}
	hard := e.Estimate(task.Request{
		Instructions: "Design and implement a distributed database migration with authentication, encryption and performance optimization. First refactor the parser, then rewrite the protocol layer. Also add tests to prove there is no race or leak, and audit the security of the transaction algorithm. After that optimize the schema and verify the concurrent behavior.",
		Outputs:      []string{"code", "docs", "analysis"},
		Deliverables: []string{"a.txt", "b.txt", "c.txt"},
	})
	if hard != task.DifficultyCritical && hard != task.DifficultyHard {
		t.Errorf("complex task = %s, want hard or critical", hard)
	}
}

func TestHeuristicEstimatorHint(t *testing.T) {
	e := NewHeuristicEstimator()
	// A strong hint pulls the estimate up at most one level when the gap is
	// two or more.
	got := e.Estimate(task.Request{Instructions: "add two numbers", DifficultyHint: "critical"})
	if got != task.DifficultyEasy {
		t.Errorf("hint pull-up = %s, want easy", got)
	}
	// A weak hint on a complex task pulls down at most one level.
	complex := "Design a distributed database migration with authentication and encryption, refactor the parser, rewrite the protocol, add tests proving no race, audit security, optimize performance."
	got = e.Estimate(task.Request{Instructions: complex, DifficultyHint: "trivial"})
	rank, _ := got.Rank()
	if rank > 0 && got == task.DifficultyCritical {
		t.Errorf("hint pull-down = %s, should be lower", got)
	}
}
