# ADR-0021: Durable backup of the harness config

Date: 2026-12-21. Status: accepted.

## Context

The opencode runner replaces the workspace's `opencode.json` and parks
`.opencode/opencode.json` while a task runs (ADR-0002), and kept the
originals only in memory. A hard kill lost the user's file. Each Claude
session starts its own server process, so two processes working in one
workspace could take Aurora's config for the original and leave it behind.

## Decision

- With `Config.StateDir` set (`~/.aurora-dispatch/harness`), the originals,
  or the fact that they did not exist, are saved atomically in a folder keyed
  by a hash of the workspace path before the workspace is touched
  (`internal/adapters/runner/configbackup`).
- Each task records a holder with its run directory. A holder is alive while
  that directory exists; the maintenance pass that removes the run directories
  of dead servers (ADR-0020) is what ends it. The last live holder to release
  restores the originals and deletes the folder.
- One operating system file lock (`flock`, `LockFileEx`) guards the sequence
  across processes. It is released when its process dies, so it never goes
  stale.
- `Runner.RestoreAbandoned` restores every workspace whose holders are all
  dead. A later acquire of the same workspace does the same.
- A release at the end of a run restores the originals, as before. A file
  edited meanwhile is first copied to `<hash>.kept-<time>`, and the task's
  summary names that folder: the edit was made on top of Aurora's own config,
  so it cannot simply stay. A
  restore of an abandoned backup may happen long after the run, so a file
  that holds neither Aurora's config nor the original is left as it is, and
  the backup folder is renamed to `<hash>.kept-<time>` instead of deleted.
- Without `StateDir` the originals stay in memory, as before.

## Consequences

- The state directory holds copies of the replaced files, which may contain
  secrets, readable only by the owner where the system supports it.
- After a crash the workspace keeps Aurora's config until the dead run
  directory is removed and a restore runs, so the server calls
  `RestoreAbandoned` after its maintenance passes, not only at startup.
- Backups set aside as `.kept-` are never deleted automatically.
