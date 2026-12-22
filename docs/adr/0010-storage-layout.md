# ADR-0010: Professional local storage under ~/.aurora-dispatch

Date: 2026-12-19. Status: accepted.

## Context

State grew from two files (a SQLite store and run directories) into
configuration, usage, logs and history. The layout needs to be explicit,
versioned and safely migratable.

## Decision

`-config` selects the configuration file; without it, it is `config.json` in the
state directory, given by `-state-dir` or the default. Changes to it take
turns through `.config.json.lock` beside it.

Layout of one state directory (default `~/.aurora-dispatch/`):

```text
~/.aurora-dispatch/
  config.json   operator configuration (ADR-0007)
  state/
    aurora.db   SQLite store, schema versioned via PRAGMA user_version
  logs/
    aurora.log  rotating structured log (slog JSON) plus .1/.2/... backups
  history/      task history (ADR-0013): index.jsonl, YYYY/MM/<task-id>.md
  runs/         ephemeral run directories, removed when tasks end
```

- **Schema versioning and migrations.** The store tracks its schema version
  in `PRAGMA user_version` and applies numbered, idempotent migration steps
  at open. Version 1 is the pre-existing schema (tasks, checkpoints,
  results); version 2 adds the append-only usage ledger.
- **Legacy migration.** A database at the old flat location
  (`~/.aurora-dispatch/aurora.db`) is migrated automatically and safely on
  first server start: the file and its WAL/SHM side files are renamed into
  `state/`, which never rewrites data and leaves the old files intact if the
  move fails.
- **Usage ledger.** The `usage` table is append-only: rows record one
  worker attempt each (task id, recorded_at, provider, model, token counts,
  steps, cost, duration) and are never updated or deleted.
- **Logs.** The server logs structured JSON into `logs/aurora.log`, rotated
  by size with numbered backups. Task lifecycle events (submitted, worker
  started, paused by limit, handoff, finished with state, cost and change
  count) are logged at info level, so normal operation is visible in the
  log alone.
- **Retention settings** in the configuration:
  - `retention_seconds` — result bundles (default 86400).
  - `log_max_size_mb` (default 10) and `log_max_backups` (default 3) —
    log rotation.
  - `history_retention_days` (default 90) — history markdown files and
    index lines older than the window are pruned at startup.

## Consequences

- Every subcommand operates on the same state directory, so server and CLI
  agree on configuration, usage and history.
- Tests never touch the real `~/.aurora-dispatch`: they point `-state-dir` at
  a temporary directory and pass a temporary config file.
