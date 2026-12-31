package projectguide

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// project writes files, given by slash path, and returns their folder.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadFindsWhatTheProjectDocuments(t *testing.T) {
	root := project(t, map[string]string{
		".git/HEAD":                       "",
		"AGENTS.md":                       "",
		"CLAUDE.md":                       "",
		"DESIGN.md":                       "",
		"CHANGELOG.md":                    "",
		"apps/web/CLAUDE.md":              "",
		"apps/web/node_modules/AGENTS.md": "",
		".worktrees/copy/AGENTS.md":       "",
		"docs/adr/0001.md":                "",
		"docs/ui.md":                      "",
		"docs/logo.png":                   "",
		".agents/skills/screen/SKILL.md":  "---\nname: screen\ndescription: >\n  Builds a screen.\n  Use for UI work.\n---\nBody: no",
		".claude/skills/screen/SKILL.md":  "---\nname: screen\ndescription: copy\n---\n",
		".claude/skills/api/SKILL.md":     "---\r\ndescription: \"Adds an endpoint\"\r\n---\r\n",
		".claude/skills/ship/SKILL.md":    "---\nname: ship\ndisable-model-invocation: true\n---\n",
	})
	guide, err := New().Read(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"AGENTS.md", "apps/web/CLAUDE.md"}; !slices.Equal(guide.Instructions, want) {
		t.Errorf("instructions = %v, want %v", guide.Instructions, want)
	}
	if want := []string{"DESIGN.md", "docs/ui.md", "docs/adr/0001.md"}; !slices.Equal(guide.Documents, want) {
		t.Errorf("documents = %v, want %v", guide.Documents, want)
	}
	want := "[{screen Builds a screen. Use for UI work. .agents/skills/screen/SKILL.md} {api Adds an endpoint .claude/skills/api/SKILL.md}]"
	if got := fmt.Sprint(guide.Skills); got != want {
		t.Errorf("skills = %s, want %s", got, want)
	}
}

func TestReadOfAFolderInsideTheRepository(t *testing.T) {
	root := project(t, map[string]string{
		".git/HEAD":                      "",
		"AGENTS.md":                      "",
		"apps/web/AGENTS.md":             "",
		".agents/skills/screen/SKILL.md": "---\nname: screen\n---\n",
	})
	guide, err := New().Read(context.Background(), filepath.Join(root, "apps", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"../../AGENTS.md", "AGENTS.md"}; !slices.Equal(guide.Instructions, want) {
		t.Errorf("instructions = %v, want %v", guide.Instructions, want)
	}
	if len(guide.Skills) != 1 || guide.Skills[0].Path != "../../.agents/skills/screen/SKILL.md" {
		t.Errorf("skills = %v", guide.Skills)
	}
}

func TestReadShowsALimitedList(t *testing.T) {
	files := map[string]string{".agents/skills/long/SKILL.md": "---\ndescription: " + strings.Repeat("é", 1000) + "\n---\n"}
	for i := range maxDocuments + 5 {
		files[fmt.Sprintf("docs/%03d.md", i)] = ""
	}
	guide, err := New().Read(context.Background(), project(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Documents) != maxDocuments || guide.MoreDocuments != 5 {
		t.Errorf("documents = %d and %d more", len(guide.Documents), guide.MoreDocuments)
	}
	if got := len([]rune(guide.Skills[0].Description)); got != maxDescription+1 {
		t.Errorf("description has %d characters", got)
	}
}

func TestReadOfAnEmptyProject(t *testing.T) {
	guide, err := New().Read(context.Background(), t.TempDir())
	if err != nil || len(guide.Instructions)+len(guide.Documents)+len(guide.Skills) > 0 {
		t.Errorf("guide = %+v, %v", guide, err)
	}
}
