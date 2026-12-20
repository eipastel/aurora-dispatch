# ADR-0004: Workspace snapshots, diffing and the failure/cancellation policy

Date: 2026-12-19. Status: **superseded** by
[ADR-0011](0011-remove-guard-revert.md).

## Context

The contract requires that a task's workspace ends holding only the
requested output (`CLAUDE.md`, clean runs), that `get_result` returns a
unified diff and the changed files, and that protected-path violations are
"found and reverted". The workspace may be any directory, with or without
git.

## Decision

**Snapshots.** Before the first worker starts, the engine captures the
workspace (`core/workspace.Capture`): every regular file with its sha256 and
content (content dropped above 8 MiB per file, recorded by hash only).
The `.git` directory is never tracked: version-control internals are not
task output.

**Diff.** `get_result`'s `diff` is a unified diff computed from the before
and after snapshots by a line-based LCS in `core/workspace` (text files
only; binary and oversized files appear as headers without hunks).
`files_changed` lists added/modified/deleted paths.

**Protected paths.** After every worker attempt the engine re-captures the
workspace, finds changes under protected globs, reverts exactly those
changes from the snapshot and records them as `violations`. Protection is
enforced by the engine + guard, not only asked for in the prompt.

**Failure and cancellation revert everything.** The contract says
`cancel_task` "reverts uncommitted worker changes"; `docs/architecture.md`
says the workspace must end as the task requested. A failed task has no
"requested output", so on `failed` and `cancelled` the engine reverts the
workspace to its before state (restore modified/deleted files, remove added
ones and now-empty created directories) and says so in the result summary.
The bundle still records what the worker had changed and produced, so
nothing is lost to the supervisor.

**Deliverables.** Documents in the bundle are the contents of the declared
deliverable files, read from the after snapshot.

## Consequences

- No git dependency, no `.gitignore` assumptions; works on any directory.
- Very large binary workspaces cost memory proportional to tracked file
  content (capped per file); this is acceptable for the delegated-task
  scale and is recorded here as the trade-off.
