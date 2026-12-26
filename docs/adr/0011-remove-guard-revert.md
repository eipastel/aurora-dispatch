# ADR-0011: Remove workspace guard enforcement and reverts

Date: 2026-12-19. Status: accepted, amended by [ADR-0032](0032-changes-from-git.md): git completes the change list. Supersedes
[ADR-0004](0004-workspace-snapshot-and-revert-policy.md).

## Context

The previous design snapshotted the workspace, diffed it after every
attempt, reverted protected-path violations and reverted all worker changes
on failure and cancellation. That design is unsafe in a shared world: work
spaces are ordinary directories that other sessions and processes may touch
at any time. An automatic revert would destroy their concurrent work, and a
whole-workspace diff would attribute other sessions' changes to the task.

## Decision

- **No automatic revert.** On violations, failures and cancellation the
  engine never touches the workspace. The worker's changes remain where the
  worker left them; cleanup stays limited to run directories.
- **Protected paths are instructions, not enforcement.** The caller's
  `protected_paths` are communicated to the worker through its instructions;
  the guard package and its violation machinery are removed.
- **Change tracking from the harness.** `files_changed` and `diff` are
  derived from what the worker itself did — its harness tool events — and
  are marked best effort where the harness does not expose file access.
  Verified harness shapes (opencode v2.6.4): the `write` tool event carries
  `path` and `content`; the `edit` tool event carries `path`, `oldString`
  and `newString`; shell events expose nothing file-related and are
  ignored.
- The result bundle drops the `violations` field. `cancel_task` keeps the
  final-state semantics but no longer claims to revert anything.

## Consequences

- Parallel sessions in one workspace are safe from aurora-dispatch's side: the
  engine only appends run directories, history and ledger rows outside the
  workspace (ADR-0012).
- The diff and the change list under-report what the worker did through
  shell commands; that limit is documented in `docs/mcp-tools.md`.
- The result summary no longer claims reversion; it says that the worker's
  changes remain.

## Relation to ADR-0004

ADR-0004 defined the snapshot/revert policy and the failure/cancellation
revert. This ADR replaces it: snapshots, diffs of whole workspaces, and
reverts are removed. `docs/mcp-tools.md` was updated in the same change.
