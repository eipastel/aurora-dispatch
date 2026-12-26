# ADR-0032: Changed files also come from git

Date: 2026-12-26. Status: accepted. Amends the change tracking of [ADR-0011](0011-remove-guard-revert.md).

## Context

`files_changed` came only from the write and edit events of the harness. Workers also change files with shell commands and scripts: 77 of 85 recorded tasks that completed on a Claude account reported 0 files, one of them after changing 22. Supervisors cannot rely on such a list.

ADR-0011 gave up comparing the workspace before and after, because another session's changes would be taken for the task's and then reverted. Nothing is reverted any more; what remains is who made the change.

## Decision

- **Compare with git.** The core asks a `ChangeTracker` for the state of the workspace before and after each run. The git adapter lists what differs from the commit the run started on, so committed work counts too, plus untracked files that git does not ignore. A file that already differed is reported only when its size or time changed again.
- **Say where it comes from.** What the worker's own events report stays as it is. The rest is added with `source: "git"`, which means "changed while the task ran", possibly by another session in the same workspace.
- **Read only and best effort.** It takes no lock, changes nothing in the repository, and is bounded in time. When git, a repository or time is missing, the list is what it was before.

## Consequences

- In a workspace of its own, such as a git worktree, the list is complete except for ignored files.
- `diff` still holds only what the harness exposed. `git diff` in the workspace shows the rest.
- A run that merges or checks out another commit reports every file that differs from its starting commit.
