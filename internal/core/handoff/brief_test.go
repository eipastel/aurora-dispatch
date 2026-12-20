package handoff

import (
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestBuildWithCheckpoint(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tk := task.Task{
		Title:        "Write the parser",
		Deliverables: []string{"parser/parser.go"},
	}
	cp := task.Checkpoint{
		Plan:         "split into lexer and parser",
		Done:         []string{"wrote the lexer"},
		FilesTouched: []string{"lexer.go"},
		Remaining:    []string{"write the parser", "add tests"},
		Note:         "lexer uses runes",
		UpdatedAt:    now.Add(-time.Minute),
	}
	brief := Build(tk, cp, "zai/glm-4.7-flash", "usage limit reached", now)
	for _, want := range []string{
		"HANDOFF BRIEF",
		"zai/glm-4.7-flash",
		"usage limit reached",
		"Do not restart finished work",
		"Write the parser",
		"parser/parser.go",
		"split into lexer and parser",
		"wrote the lexer",
		"lexer.go",
		"write the parser",
		"lexer uses runes",
	} {
		if !strings.Contains(brief.Text, want) {
			t.Errorf("brief missing %q:\n%s", want, brief.Text)
		}
	}
}

func TestBuildWithoutCheckpoint(t *testing.T) {
	now := time.Now()
	brief := Build(task.Task{Title: "t"}, task.Checkpoint{}, "a/b", "limit", now)
	if !strings.Contains(brief.Text, "left no checkpoint") {
		t.Errorf("empty checkpoint should tell the worker to inspect state:\n%s", brief.Text)
	}
	if !strings.Contains(brief.Text, "a/b") {
		t.Errorf("brief should name the previous model:\n%s", brief.Text)
	}
}
