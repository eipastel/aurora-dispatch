package routing

import (
	"errors"
	"slices"
	"strings"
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

func TestSelectNearestRange(t *testing.T) {
	model := func(id, low, high string) ModelInfo {
		return ModelInfo{ID: id, Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: low, Max: high}}
	}
	strong, light := model("strong/b", "hard", "critical"), model("light/a", "easy", "medium")
	tests := []struct {
		name       string
		models     []ModelInfo
		difficulty task.Difficulty
		want       string
	}{
		{"below every range", []ModelInfo{strong, light}, task.DifficultyTrivial, "light/a"},
		{"above every range", []ModelInfo{light, model("mid/c", "medium", "hard")}, task.DifficultyCritical, "mid/c"},
		{"gap, equally near", []ModelInfo{model("low/d", "trivial", "easy"), strong}, task.DifficultyMedium, "strong/b"},
	}
	for _, tt := range tests {
		if got, err := Select(tt.models, tt.difficulty, "", nil); err != nil || got.ID != tt.want {
			t.Errorf("%s: got %s, %v; want %s", tt.name, got.ID, err, tt.want)
		}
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

func TestSelectManual(t *testing.T) {
	manual := ModelInfo{ID: "paid/m", Status: ModelAvailable, Manual: true, DifficultyRange: DifficultyRange{Min: "trivial", Max: "critical"}}
	auto := ModelInfo{ID: "cheap/a", Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "easy"}}
	limited := auto
	limited.Status = ModelLimited
	tests := []struct {
		name    string
		models  []ModelInfo
		forced  string
		want    string
		wantErr error
	}{
		{"skipped even when only it covers the task", []ModelInfo{manual, auto}, "", "cheap/a", nil},
		{"skipped when nothing else can run", []ModelInfo{manual, limited}, "", "", ErrNoModel},
		{"runs when forced", []ModelInfo{manual, auto}, "paid/m", "paid/m", nil},
	}
	for _, tt := range tests {
		got, err := Select(tt.models, task.DifficultyCritical, tt.forced, nil)
		if got.ID != tt.want || !errors.Is(err, tt.wantErr) {
			t.Errorf("%s: got %q, %v; want %q, %v", tt.name, got.ID, err, tt.want, tt.wantErr)
		}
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
	// A short text may point at a file with a large task, in any language.
	for _, short := range []string{"add two numbers", "Leia o arquivo tarefa.txt: ele tem a tarefa completa. Execute-a."} {
		if got := e.Estimate(task.Request{Instructions: short}); got != task.DifficultyMedium {
			t.Errorf("%q = %s, want medium", short, got)
		}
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

func TestHintDecidesTheDifficulty(t *testing.T) {
	complex := "Design a distributed database migration with authentication and encryption, refactor the parser, rewrite the protocol, add tests proving no race, audit security, optimize performance."
	for _, tt := range []struct{ instructions, hint string }{
		{"add two numbers", "critical"}, {complex, "trivial"}, {complex, "medium"},
	} {
		got := NewHeuristicEstimator().Estimate(task.Request{Instructions: tt.instructions, DifficultyHint: tt.hint})
		if string(got) != tt.hint {
			t.Errorf("hint %s = %s", tt.hint, got)
		}
	}
}

// Steps count in any language, because the keywords are English only.
func TestEstimatorCountsListedSteps(t *testing.T) {
	items := []string{"Corrigir a tela inicial do jogo", "Ajustar o menu de cima", "Trocar o texto da ajuda",
		"Conferir o som de cada passo", "Alinhar os ícones do mapa", "Rever as cores do inventário", "Encurtar a abertura"}
	items = slices.Repeat(items, 5) // Long enough for the steps to decide.
	prose := strings.Join(items, ", ")
	steps := "- " + strings.Join(items, "\n- ")
	e := NewHeuristicEstimator()
	a, _ := e.Estimate(task.Request{Instructions: prose}).Rank()
	b, _ := e.Estimate(task.Request{Instructions: steps}).Rank()
	if b <= a {
		t.Errorf("listed steps rank %d, prose rank %d", b, a)
	}
}

func TestSelectPassesOverUnreliableModels(t *testing.T) {
	hard := func(id string, completed, failed int) ModelInfo {
		return ModelInfo{ID: id, Status: ModelAvailable, DifficultyRange: DifficultyRange{Min: "trivial", Max: "critical"},
			TrackRecords: map[task.Difficulty]TrackRecord{task.DifficultyHard: {Completed: completed, Failed: failed}}}
	}
	tests := []struct {
		name       string
		models     []ModelInfo
		difficulty task.Difficulty
		want       string
	}{
		{"mostly failed", []ModelInfo{hard("a/a", 1, 4), hard("b/b", 0, 0)}, task.DifficultyHard, "b/b"},
		{"too few tasks to judge", []ModelInfo{hard("a/a", 0, 4), hard("b/b", 0, 0)}, task.DifficultyHard, "a/a"},
		{"half failed", []ModelInfo{hard("a/a", 5, 5), hard("b/b", 0, 0)}, task.DifficultyHard, "a/a"},
		{"another difficulty", []ModelInfo{hard("a/a", 0, 9), hard("b/b", 0, 0)}, task.DifficultyEasy, "a/a"},
		{"nobody better", []ModelInfo{hard("a/a", 0, 9), hard("b/b", 0, 9)}, task.DifficultyHard, "a/a"},
	}
	for _, tt := range tests {
		if got, err := Select(tt.models, tt.difficulty, "", nil); err != nil || got.ID != tt.want {
			t.Errorf("%s: got %s, %v; want %s", tt.name, got.ID, err, tt.want)
		}
	}
}
