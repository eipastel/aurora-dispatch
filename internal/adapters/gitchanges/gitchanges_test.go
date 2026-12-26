package gitchanges

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// run executes git in the workspace.
func run(t *testing.T, ws string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.autocrlf=false", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = ws
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// write creates or replaces a file.
func write(t *testing.T, ws, path, content string) {
	t.Helper()
	full := filepath.Join(ws, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// remove deletes a file.
func remove(t *testing.T, ws, path string) {
	t.Helper()
	if err := os.Remove(filepath.Join(ws, path)); err != nil {
		t.Fatal(err)
	}
}

// changesOf returns what the tracker finds after act, by path.
func changesOf(t *testing.T, tracker *Tracker, ws string, act func()) map[string]string {
	t.Helper()
	changes, err := tracker.Begin(context.Background(), ws)
	if err != nil || changes == nil {
		t.Fatalf("begin: %v, tracked %v", err, changes != nil)
	}
	act()
	found, err := changes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, c := range found {
		if c.Source != task.SourceGit {
			t.Errorf("%s has source %q", c.Path, c.Source)
		}
		got[c.Path] = c.Change
	}
	return got
}

// expect compares the found changes with the wanted ones.
func expect(t *testing.T, got, want map[string]string) {
	t.Helper()
	for path, change := range want {
		if got[path] != change {
			t.Errorf("%s = %q, want %q", path, got[path], change)
		}
	}
	for path, change := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("unexpected %s %s", change, path)
		}
	}
}

func TestChangesCommittedOrNot(t *testing.T) {
	ws := t.TempDir()
	run(t, ws, "init", "-q")
	write(t, ws, ".gitignore", "ignored.log\n")
	for _, name := range []string{"committed.txt", "edited.txt", "deleted.txt", "same.txt", "dirty.txt", "dirtier.txt", "back.txt"} {
		write(t, ws, name, "base\n")
	}
	run(t, ws, "add", ".")
	run(t, ws, "commit", "-qm", "base")
	// What somebody left before the task is not the task's.
	write(t, ws, "dirty.txt", "left before\n")
	write(t, ws, "dirtier.txt", "left before\n")
	write(t, ws, "back.txt", "left before\n")
	write(t, ws, "old new.txt", "untracked before\n")
	write(t, ws, "gone.txt", "untracked before\n")

	got := changesOf(t, New("opencode.json"), ws, func() {
		write(t, ws, "committed.txt", "by the worker\n")
		write(t, ws, "sub/açaí.txt", "by the worker\n")
		run(t, ws, "add", "committed.txt", "sub")
		run(t, ws, "commit", "-qm", "work")
		write(t, ws, "edited.txt", "by the worker\n")
		write(t, ws, "dirtier.txt", "changed again by the worker\n")
		write(t, ws, "back.txt", "base\n")
		write(t, ws, "new.txt", "by the worker\n")
		write(t, ws, "ignored.log", "x")
		write(t, ws, "opencode.json", "{}")
		remove(t, ws, "deleted.txt")
		remove(t, ws, "gone.txt")
	})
	expect(t, got, map[string]string{
		"committed.txt": "modified", "sub/açaí.txt": "added", "edited.txt": "modified", "dirtier.txt": "modified",
		"back.txt": "modified", "new.txt": "added", "deleted.txt": "deleted", "gone.txt": "deleted",
	})
}

// The workspace may be a folder of a repository, without any commit yet.
func TestSubfolderOfARepositoryWithoutCommits(t *testing.T) {
	repo := t.TempDir()
	run(t, repo, "init", "-q")
	ws := filepath.Join(repo, "app")
	write(t, ws, "before.txt", "x")
	got := changesOf(t, New(), ws, func() {
		write(t, ws, "in.txt", "x")
		write(t, repo, "outside.txt", "x")
	})
	expect(t, got, map[string]string{"in.txt": "added"})
}

func TestAWorkspaceOutsideGitIsNotTracked(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(ws))
	if changes, err := New().Begin(context.Background(), ws); err != nil || changes != nil {
		t.Errorf("tracked = %v, %v; want not tracked", changes != nil, err)
	}
}
