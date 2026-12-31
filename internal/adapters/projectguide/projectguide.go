// Package projectguide finds what a project tells whoever works on it: its
// instruction files, documents and skills.
package projectguide

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// The bounds of what a worker is shown, which it pays for on every step.
const (
	maxInstructions = 20
	maxDocuments    = 30
	maxSkills       = 40
)

// The bounds of the search, for very large workspaces.
const (
	maxDepth   = 4
	maxEntries = 50000
	maxParents = 8
)

// ignoredFolders hold code of others or build output.
var ignoredFolders = []string{"node_modules", "vendor", "dist", "build", "target", "bin", "obj", "venv"}

// Reader reads project guides from the filesystem.
type Reader struct{}

// New returns a reader.
func New() Reader { return Reader{} }

// Read finds the guide of the project in workspace. A workspace inside a git
// repository also gets the instructions and skills of the folders above it.
func (Reader) Read(ctx context.Context, workspace string) (core.ProjectGuide, error) {
	var guide core.ProjectGuide
	for _, dir := range withParents(workspace) {
		if name := instructionsIn(dir); name != "" {
			guide.Instructions = append(guide.Instructions, relative(workspace, filepath.Join(dir, name)))
		}
		guide.Skills = addSkills(guide.Skills, workspace, dir)
	}
	guide.Skills = guide.Skills[:min(len(guide.Skills), maxSkills)]

	nested, nestedErr := nestedInstructions(ctx, workspace)
	guide.Instructions = append(guide.Instructions, nested...)
	guide.Instructions = guide.Instructions[:min(len(guide.Instructions), maxInstructions)]

	documents, docsErr := documentsIn(ctx, workspace)
	shown := min(len(documents), maxDocuments)
	guide.Documents, guide.MoreDocuments = documents[:shown], len(documents)-shown
	return guide, errors.Join(nestedErr, docsErr)
}

// withParents returns the folders from the repository root down to workspace,
// or only workspace when it is in no repository.
func withParents(workspace string) []string {
	dirs := []string{workspace}
	for dir := workspace; len(dirs) <= maxParents; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			slices.Reverse(dirs)
			return dirs
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dirs = append(dirs, parent)
		dir = parent
	}
	return dirs[:1]
}

// instructionsIn returns the instruction file of a folder: AGENTS.md, or
// CLAUDE.md when there is no AGENTS.md.
func instructionsIn(dir string) string {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return name
		}
	}
	return ""
}

// nestedInstructions finds the instruction files of the folders below the
// workspace.
func nestedInstructions(ctx context.Context, workspace string) ([]string, error) {
	var found []string
	err := walk(ctx, workspace, func(path string, entry fs.DirEntry) {
		if !entry.IsDir() || path == workspace {
			return
		}
		if name := instructionsIn(path); name != "" {
			found = append(found, relative(workspace, filepath.Join(path, name)))
		}
	})
	return found, err
}

// documentsIn lists the Markdown files of the workspace root and its docs
// folder, the least nested first.
func documentsIn(ctx context.Context, workspace string) ([]string, error) {
	var found []string
	add := func(path string, entry fs.DirEntry) {
		name := strings.ToLower(entry.Name())
		if entry.IsDir() || filepath.Ext(name) != ".md" ||
			slices.Contains([]string{"agents.md", "claude.md", "changelog.md"}, name) {
			return
		}
		found = append(found, relative(workspace, path))
	}
	entries, err := os.ReadDir(workspace)
	for _, entry := range entries {
		add(filepath.Join(workspace, entry.Name()), entry)
	}
	if docs := filepath.Join(workspace, "docs"); isDir(docs) {
		err = errors.Join(err, walk(ctx, docs, add))
	}
	slices.SortStableFunc(found, func(a, b string) int {
		return strings.Count(a, "/") - strings.Count(b, "/")
	})
	return found, err
}

// walk visits the folders and files under root, within the bounds. What cannot
// be read is skipped.
func walk(ctx context.Context, root string, visit func(path string, entry fs.DirEntry)) error {
	seen := 0
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if seen++; seen > maxEntries {
			return fs.SkipAll
		}
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() && path != root {
			name := entry.Name()
			depth := strings.Count(relative(root, path), "/") + 1
			if strings.HasPrefix(name, ".") || slices.Contains(ignoredFolders, name) || depth > maxDepth {
				return fs.SkipDir
			}
		}
		visit(path, entry)
		return nil
	})
}

// isDir reports whether path is a folder.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// relative returns path as the worker sees it from the workspace.
func relative(workspace, path string) string {
	rel, err := filepath.Rel(workspace, path)
	if err != nil {
		rel = path
	}
	return filepath.ToSlash(rel)
}
