// Package gitchanges implements the core change tracker with git: it lists
// what changed in a workspace between two moments, committed or not. It only
// reads the repository. See docs/adr/0032-changes-from-git.md.
package gitchanges

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/proc"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// emptyTree is git's name for a tree without files: the base of a repository
// that has no commit yet.
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Tracker finds workspace changes with git.
type Tracker struct {
	ignored []string
}

// New returns a tracker that never reports the ignored paths, relative to the
// workspace and slash-separated.
func New(ignored ...string) *Tracker { return &Tracker{ignored: ignored} }

// file is one path that differs from the base commit.
type file struct {
	change string
	// size and modified tell whether the file changed again.
	size, modified int64
}

// Begin remembers the current commit and the files that already differ from
// it. A workspace outside git, or a machine without git, is not tracked.
func (t *Tracker) Begin(ctx context.Context, workspace string) (func(context.Context) ([]task.FileChange, error), error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, nil
	}
	if _, err := git(ctx, workspace, "rev-parse", "--is-inside-work-tree"); err != nil {
		return nil, ctx.Err()
	}
	base := emptyTree
	if out, err := git(ctx, workspace, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		base = strings.TrimSpace(string(out))
	}
	before, err := t.differing(ctx, workspace, base)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) ([]task.FileChange, error) {
		after, err := t.differing(ctx, workspace, base)
		if err != nil {
			return nil, err
		}
		return compare(workspace, before, after), nil
	}, nil
}

// differing lists the files of the workspace that differ from the base
// commit, with the untracked ones that git does not ignore.
func (t *Tracker) differing(ctx context.Context, workspace, base string) (map[string]file, error) {
	status, err := git(ctx, workspace, "diff", "--name-status", "--no-renames", "--no-ext-diff", "--relative", "-z", base, "--", ".")
	if err != nil {
		return nil, err
	}
	untracked, err := git(ctx, workspace, "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		return nil, err
	}
	files := make(map[string]file)
	fields := strings.Split(string(status), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		t.add(files, workspace, fields[i+1], changeOf(fields[i]))
	}
	for _, path := range strings.Split(string(untracked), "\x00") {
		t.add(files, workspace, path, task.ChangeAdded)
	}
	return files, nil
}

// add records one path unless it is ignored.
func (t *Tracker) add(files map[string]file, workspace, path, change string) {
	if path == "" || slices.Contains(t.ignored, path) {
		return
	}
	f := file{change: change}
	if info, err := os.Lstat(filepath.Join(workspace, filepath.FromSlash(path))); err == nil {
		f.size, f.modified = info.Size(), info.ModTime().UnixNano()
	}
	files[path] = f
}

// changeOf translates a git status letter.
func changeOf(status string) string {
	switch status {
	case "A":
		return task.ChangeAdded
	case "D":
		return task.ChangeDeleted
	}
	return task.ChangeModified
}

// compare returns what differs between two moments, sorted by path.
func compare(workspace string, before, after map[string]file) []task.FileChange {
	var changes []task.FileChange
	report := func(path, change string) {
		changes = append(changes, task.FileChange{Path: path, Change: change, Source: task.SourceGit})
	}
	for path, now := range after {
		was, known := before[path]
		switch {
		case !known:
			report(path, now.change)
		case was == now:
		case now.change == task.ChangeDeleted || was.change == task.ChangeDeleted:
			report(path, now.change)
		default: // It existed before the run, whatever git calls it.
			report(path, task.ChangeModified)
		}
	}
	for path, was := range before {
		if _, still := after[path]; still {
			continue
		}
		// It is again as in the base commit, or a new file is gone.
		_, err := os.Lstat(filepath.Join(workspace, filepath.FromSlash(path)))
		switch {
		case err != nil:
			report(path, task.ChangeDeleted)
		case was.change == task.ChangeDeleted:
			report(path, task.ChangeAdded)
		default:
			report(path, task.ChangeModified)
		}
	}
	slices.SortFunc(changes, func(a, b task.FileChange) int { return strings.Compare(a.Path, b.Path) })
	return changes
}

// git runs one read-only git command in the workspace.
func git(ctx context.Context, workspace string, args ...string) ([]byte, error) {
	// A configured file system monitor would start a program of its own.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = workspace
	// Without optional locks a concurrent git command never fails because of us.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	proc.Configure(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
