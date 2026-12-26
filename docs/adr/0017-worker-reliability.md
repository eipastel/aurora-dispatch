# ADR 0017: Worker reliability

## Status

Accepted, amended by [ADR-0031](0031-partial-tasks.md): an incomplete task is `partial`, and `BLOCKED` is the marker of a failed one.

## Context

Eight parallel tasks on a free model failed in seconds with only "exit status 1". Reproducing it showed the harness ends the run with a final `error` event (`provider.free-limit`, status 429) and exit code 1, and the runner only looked at `retry` events, so the limit was never recognised and no handoff happened. Separately, a worker read "protected" as "must not even read" and gave up, and a worker that did nothing was recorded as completed.

## Decision

- The stream treats a final `error` event like a `retry`: a limit signal becomes a handoff to another model, any other error becomes the failure detail. A bare exit status now says that no reason was reported.
- A model that hit its limit rests for `limit_cooldown_minutes` for every task (a catalog cooldown), so parallel tasks do not each rediscover an exhausted quota. Key-level limits keep their own pool cooldown.
- Workers end their final message with `AURORA-STATUS: DONE` or `AURORA-STATUS: INCOMPLETE - <reason>`. The marker is structural, so no language-specific guessing: incomplete becomes a failed task with the reason, a missing marker counts as done, but a worker with no final message at all fails: silence confirms nothing.
- Instructions say protected paths are read-only (reading is expected) and that a worker must not stop early.

## Consequences

Tasks that run out of quota continue elsewhere from their checkpoint instead of failing, and a worker that quits is visible as failed.
