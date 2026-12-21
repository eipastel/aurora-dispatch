package opencode

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// toolInput carries the fields the file-changing tools expose.
type toolInput struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	OldString string `json:"oldString"`
	NewString string `json:"newString"`
}

// consumeTool records file changes the harness tool events expose. Only the
// write and edit tools carry enough information; other tools are ignored,
// which makes the tracking best effort.
func (s *stream) consumeTool(ev streamEvent) {
	if ev.Part == nil || ev.Part.State == nil {
		return
	}
	switch ev.Part.Tool {
	case "write", "edit":
	default:
		return
	}
	var in toolInput
	if err := json.Unmarshal(ev.Part.State.Input, &in); err != nil || in.Path == "" {
		return
	}
	rel := s.relative(in.Path)
	if rel == "" {
		return
	}
	kind := "modified"
	if ev.Part.Tool == "write" {
		kind = "added"
	}
	s.files = append(s.files, task.FileChange{Path: rel, Change: kind})
	s.diffs = append(s.diffs, toolDiff(ev.Part.Tool, rel, in))
	if in.Content != "" {
		s.contents[rel] = in.Content
	}
}

// relative shortens an absolute tool path against the workspace root,
// returning "" for paths outside the workspace.
func (s *stream) relative(path string) string {
	rel, err := filepath.Rel(s.root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// dedupeFiles keeps the last change kind per path, preserving first-seen
// order: a write followed by an edit of the same file collapses to one
// modified entry.
func dedupeFiles(files []task.FileChange) []task.FileChange {
	index := map[string]int{}
	out := make([]task.FileChange, 0, len(files))
	for _, f := range files {
		if i, ok := index[f.Path]; ok {
			out[i] = f
			continue
		}
		index[f.Path] = len(out)
		out = append(out, f)
	}
	return out
}

// documents renders the written file contents, sorted by path.
func (s *stream) documents() []task.Document {
	paths := make([]string, 0, len(s.contents))
	for p := range s.contents {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	docs := make([]task.Document, 0, len(paths))
	for _, p := range paths {
		docs = append(docs, task.Document{Path: p, Content: s.contents[p]})
	}
	return docs
}

// toolDiff synthesizes a small unified diff from what the tool exposed.
func toolDiff(tool, relPath string, in toolInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	switch tool {
	case "write":
		b.WriteString("new file mode\n")
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", countLines(in.Content))
		for _, line := range splitWriteLines(in.Content) {
			fmt.Fprintf(&b, "+%s\n", line)
		}
	case "edit":
		fmt.Fprintf(&b, "@@ -1,1 +1,1 @@\n")
		for _, line := range strings.Split(strings.TrimRight(in.OldString, "\n"), "\n") {
			fmt.Fprintf(&b, "-%s\n", line)
		}
		for _, line := range strings.Split(strings.TrimRight(in.NewString, "\n"), "\n") {
			fmt.Fprintf(&b, "+%s\n", line)
		}
	}
	return b.String()
}

// countLines counts the lines of a written content block.
func countLines(content string) int {
	if content == "" {
		return 0
	}
	n := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		n++
	}
	return n
}

// splitWriteLines splits written content into diff lines.
func splitWriteLines(content string) []string {
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return nil
	}
	return strings.Split(content, "\n")
}
