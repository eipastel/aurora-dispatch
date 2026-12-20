# ADR-0009: Per-attempt usage metrics and the usage ledger

Date: 2026-12-19. Status: accepted.

## Context

Usage was recorded per model with only input tokens, output tokens and
seconds. Cost control and capacity planning need reasoning and cache
tokens, the number of model steps and the cost in USD, per attempt and in
aggregate.

## Decision

**Usage record.** One entry per worker attempt with: provider, model, input
tokens, output tokens, reasoning tokens, cache read tokens, cache write
tokens, steps, cost in USD (when the harness reports it) and duration. The
summed view is used in result bundles and reports.

**Verified harness behavior** (opencode v2.6.4 against
`openrouter/z-ai/glm-5.3-flash`, real run):

- Each model step emits a `step_finish` part carrying
  `tokens: {input, output, reasoning, cache {read, write}}` and `cost` in
  USD. Real values observed: input 12661, output 37, reasoning 70,
  cache.read 0 (and 12544 on the follow-up step thanks to prompt caching),
  cost 0.00083041125 and 0.0002177965 for two steps.
- The number of steps equals the number of `step_finish` events.
- File-changing tools surface as `tool_use` parts with `part.tool`
  (`write`, `edit`, `shell`, ...), `part.state.input` (write: `path`,
  `content`; edit: `path`, `oldString`, `newString`) and
  `part.state.output`. See ADR-0011 for how file changes and diffs derive
  from them.

**Exposure.**

- `get_result.usage` lists the per-attempt entries.
- `get_task` includes the usage recorded so far.
- The new `get_usage` tool aggregates the ledger with optional `since`,
  `until` (RFC3339) and `model` filters, grouped totals by model and by day
  (dates in UTC).
- `aurora-dispatch usage` prints the same report on the command line.

## Consequences

- Usage survives process restarts (ledger in the SQLite store, ADR-0010).
- Cost is 0 for providers/harness versions that do not report it; the field
  is always present.
