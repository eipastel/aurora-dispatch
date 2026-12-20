# ADR-0013: Standardized task history outside any workspace

Date: 2026-12-19. Status: accepted.

## Context

After a task ends, its story is only in the result bundle (which expires
with the retention window) and in log lines. Operators need a durable,
grep-friendly record of what ran, where, on which model, at what cost.

## Decision

After every task — any final state, including cancelled and failed — the
engine writes the standardized history outside any workspace:

- `~/.aurora-dispatch/history/index.jsonl` gets exactly one appended line per
  finished task. One JSON object per line with the fields: `task_id`,
  `title`, `workspace`, `state`, `created_at`, `updated_at` (RFC3339 UTC),
  `models` (comma-separated, in order), `duration_seconds`, `input_tokens`,
  `output_tokens`, `cost_usd`, `changed_files`, `handoff_count` and
  `summary` (one sentence, at most 200 characters).
- `~/.aurora-dispatch/history/YYYY/MM/<task-id>.md` holds a short
  fixed-format summary: title, outcome (state), model, tokens, cost, files
  changed, handoffs, duration, the summary sentence and the workspace path.
- `aurora-dispatch history [--last N]` prints the newest index entries.
- History is never written into a workspace, and `runs/` directories are
  removed as before — the history is the durable trace.
- Retention: history files and index lines older than
  `history_retention_days` (default 90) are pruned at startup.

The format is documented in `docs/history-format.md`.

## Consequences

- The index is append-only during operation; pruning is the only rewrite
  and happens at startup.
- Malformed index lines are tolerated by readers and dropped by pruning.
