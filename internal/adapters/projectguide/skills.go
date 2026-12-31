package projectguide

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// maxDescription is how many characters of a skill's description are shown.
const maxDescription = 300

// skillFolders are where agents keep the skills of a project. The first one
// that has a skill of a given name wins.
var skillFolders = []string{".agents/skills", ".claude/skills", ".opencode/skills"}

// addSkills appends the skills of one folder of the project that are not in
// the list yet.
func addSkills(skills []core.ProjectSkill, workspace, dir string) []core.ProjectSkill {
	for _, folder := range skillFolders {
		base := filepath.Join(dir, filepath.FromSlash(folder))
		entries, err := os.ReadDir(base)
		if err != nil {
			continue // Most projects have only one of them.
		}
		for _, entry := range entries {
			path := filepath.Join(base, entry.Name(), "SKILL.md")
			content, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			fields := frontmatter(string(content))
			name := cmp.Or(fields["name"], entry.Name())
			known := slices.ContainsFunc(skills, func(s core.ProjectSkill) bool { return s.Name == name })
			// The author reserved such a skill for people.
			if known || fields["disable-model-invocation"] == "true" {
				continue
			}
			skills = append(skills, core.ProjectSkill{
				Name:        name,
				Description: shorten(fields["description"]),
				Path:        relative(workspace, path),
			})
		}
	}
	return skills
}

// frontmatter reads the top-level text fields of a Markdown file's YAML
// header. Skills use only plain, quoted and block text there.
func frontmatter(content string) map[string]string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	fields := map[string]string{}
	if strings.TrimSpace(strings.TrimPrefix(lines[0], "\ufeff")) != "---" {
		return fields
	}
	key := ""
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") { // Continues the field above.
			fields[key] = strings.TrimSpace(fields[key] + " " + strings.TrimSpace(line))
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if strings.HasPrefix(value, ">") || strings.HasPrefix(value, "|") {
			value = ""
		}
		fields[key] = value
	}
	for name, value := range fields {
		if len(value) > 1 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			fields[name] = value[1 : len(value)-1]
		}
	}
	return fields
}

// shorten cuts a description that is too long.
func shorten(text string) string {
	runes := []rune(text)
	if len(runes) <= maxDescription {
		return text
	}
	return string(runes[:maxDescription]) + "…"
}
