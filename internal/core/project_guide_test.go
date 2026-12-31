package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/adapters/provider/fake"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/memory"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// fixedProject answers the same guide for every workspace.
type fixedProject struct {
	guide core.ProjectGuide
	err   error
}

// Read implements core.ProjectReader.
func (f fixedProject) Read(context.Context, string) (core.ProjectGuide, error) { return f.guide, f.err }

// promptRunner keeps the prompt of the last run.
type promptRunner struct{ prompt string }

// Run implements core.Runner.
func (r *promptRunner) Run(_ context.Context, spec core.RunnerSpec) (core.Outcome, error) {
	r.prompt = spec.Prompt
	return core.Outcome{Status: core.OutcomeCompleted, Summary: "done"}, nil
}

func TestWorkersSeeWhatTheProjectDocuments(t *testing.T) {
	guide := core.ProjectGuide{
		Instructions:  []string{"AGENTS.md"},
		Documents:     []string{"docs/ui.md"},
		MoreDocuments: 7,
		Skills:        []core.ProjectSkill{{Name: "screen", Description: "Builds a screen.", Path: ".agents/skills/screen/SKILL.md"}},
	}
	all := []string{"PROJECT\n", "AGENTS.md", "docs/ui.md and 7 more", "screen (.agents/skills/screen/SKILL.md): Builds a screen."}
	for name, tt := range map[string]struct {
		project fixedProject
		want    []string
	}{
		"complete":           {fixedProject{guide: guide}, all},
		"found before error": {fixedProject{guide: guide, err: errors.New("slow disk")}, all},
		"nothing documented": {fixedProject{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &promptRunner{}
			e := startEngine(t, testCfg(), memory.New(), runsDir(t), runner,
				fake.New(fake.Simple("cheap/a", "trivial", "easy")), core.WithProjectReader(tt.project))
			if got := waitDone(t, e, submit(t, e, nil).ID); got.State != task.StateCompleted {
				t.Fatalf("state = %s (%s)", got.State, got.Error)
			}
			for _, want := range tt.want {
				if !strings.Contains(runner.prompt, want) {
					t.Errorf("%q is missing in:\n%s", want, runner.prompt)
				}
			}
			if tt.want == nil && strings.Contains(runner.prompt, "PROJECT\n") {
				t.Errorf("an empty section was added:\n%s", runner.prompt)
			}
		})
	}
}
