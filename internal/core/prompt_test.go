package core

import (
	"strings"
	"testing"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestBuildPromptSections(t *testing.T) {
	code := []task.OutputKind{task.OutputCode}
	tests := []struct {
		name string
		task task.Task
		want []string
		not  []string
	}{
		{"bare task", task.Task{}, []string{"TESTING: FOCUSED", "TIME LIMIT: this run is stopped after 2h0m0s", "CHECKPOINT FILE: "}, []string{"ROLE:"}},
		{"role from the output", task.Task{Outputs: code}, []string{"ROLE: CODER"}, nil},
		{"the role wins over the output", task.Task{Outputs: code, Role: task.RoleTester}, []string{"ROLE: TESTER"}, []string{"ROLE: CODER"}},
		{"review", task.Task{Outputs: []task.OutputKind{task.OutputReview}}, []string{"ROLE: REVIEWER"}, nil},
		{"no tests", task.Task{Testing: task.TestingNone}, []string{"TESTING: NONE"}, []string{"TESTING: FOCUSED"}},
		{"deliverables", task.Task{Deliverables: []string{"a.txt"}}, []string{"a.txt"}, nil},
	}
	for _, tt := range tests {
		prompt := BuildPrompt(tt.task, ProjectGuide{}, "", "/runs/t/checkpoint.json", 2*time.Hour)
		for _, want := range tt.want {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: %q is missing", tt.name, want)
			}
		}
		for _, not := range append(tt.not, "create no files") {
			if strings.Contains(prompt, not) {
				t.Errorf("%s: %q should not be there", tt.name, not)
			}
		}
	}
}

// Every value the contract accepts must reach the worker as text.
func TestEveryRoleAndTestingLevelHasASection(t *testing.T) {
	for _, r := range []task.Role{task.RoleCoder, task.RoleReviewer, task.RoleTester, task.RoleWriter} {
		if roleSections[r] == "" {
			t.Errorf("role %s has no section", r)
		}
	}
	for _, l := range []task.Testing{task.TestingNone, task.TestingBuild, task.TestingFocused, task.TestingFull} {
		if testingSections[l] == "" {
			t.Errorf("testing level %s has no section", l)
		}
	}
}
