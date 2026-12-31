package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// projectGuideTimeout bounds one look at what a project documents.
const projectGuideTimeout = 5 * time.Second

// ProjectGuide is what a project tells whoever works on it. Paths are relative
// to the workspace, with forward slashes.
type ProjectGuide struct {
	// Instructions lists the AGENTS.md or CLAUDE.md files that apply.
	Instructions []string
	// Documents lists the project's documents, the most general first.
	Documents []string
	// MoreDocuments counts the documents left out of Documents.
	MoreDocuments int
	// Skills lists the project's own skills.
	Skills []ProjectSkill
}

// ProjectSkill is one written procedure of a project.
type ProjectSkill struct {
	// Name identifies the skill.
	Name string
	// Description says what it does and when to use it.
	Description string
	// Path is its SKILL.md.
	Path string
}

// ProjectReader finds the guide of a project. Workers get it in their prompt,
// because a harness may not load skills or instructions by itself.
type ProjectReader interface {
	// Read returns what it found, also together with an error.
	Read(ctx context.Context, workspace string) (ProjectGuide, error)
}

// WithProjectReader attaches the project reader.
func WithProjectReader(reader ProjectReader) EngineOption {
	return func(e *Engine) { e.projects = reader }
}

// projectGuide reads the guide of a task's workspace. It is best effort: a
// failure never affects the task.
func (e *Engine) projectGuide(ctx context.Context, t task.Task) ProjectGuide {
	if e.projects == nil {
		return ProjectGuide{}
	}
	ctx, cancel := context.WithTimeout(ctx, projectGuideTimeout)
	defer cancel()
	guide, err := e.projects.Read(ctx, t.Workspace)
	if err != nil {
		e.logger.Warn("project guide incomplete", "task", t.ID, "error", err)
	}
	return guide
}

// section renders the guide for the worker's prompt, empty when the project
// has nothing.
func (g ProjectGuide) section() string {
	var b strings.Builder
	if len(g.Instructions) > 0 {
		fmt.Fprintf(&b, "- Instructions (one inside a folder applies to that folder): %s\n", strings.Join(g.Instructions, ", "))
	}
	if len(g.Documents) > 0 {
		fmt.Fprintf(&b, "- Documents: %s", strings.Join(g.Documents, ", "))
		if g.MoreDocuments > 0 {
			fmt.Fprintf(&b, " and %d more in the same folders", g.MoreDocuments)
		}
		b.WriteString("\n")
	}
	if len(g.Skills) > 0 {
		b.WriteString("- Skills:\n")
		for _, s := range g.Skills {
			fmt.Fprintf(&b, "  - %s (%s): %s\n", s.Name, s.Path, s.Description)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "PROJECT\nWhat this project documents. Paths are relative to the workspace.\n" + b.String()
}
