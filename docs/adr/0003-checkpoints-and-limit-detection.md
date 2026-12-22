# ADR-0003: Checkpoint protocol and limit detection

Date: 2026-12-19. Status: accepted.

## Context

A task survives a model limit by continuing from the last checkpoint
(`docs/architecture.md`). Checkpoints must never land in the workspace, and
the engine must decide whether a worker ended because of a limit or because
of a real failure.

## Decision

**Checkpoint protocol.** The engine builds the worker prompt with the
absolute path of `<run-dir>/checkpoint.json` (run dirs live under
`~/.aurora-dispatch/runs/<task-id>`, outside any workspace). The prompt orders
the worker to rewrite that file atomically after planning and after every
finished step, with the shape:

```json
{
  "plan": "string",
  "done": ["string"],
  "files_touched": ["string"],
  "remaining": ["string"],
  "note": "string",
  "updated_at": "RFC3339"
}
```

The engine reads the file through the scratch port while the worker runs and
after every attempt; the latest checkpoint feeds `get_task` progress and the
handoff brief (`core/handoff`). The worker never writes task state into the
workspace.

**Limit detection.** The runner classifies each execution as `completed`,
`limit_hit` or `failed`. For opencode (ADR-0002) a run is `limit_hit` when
the NDJSON stream reports retry events with `error.type =
"provider.rate-limit"` (or status 429 / message `rate limit`) and the process
did not complete; anything else with a non-zero exit is `failed`. Fake
runners report the outcome directly, which is what the handoff tests use.
An error about the request itself (context or output too long) is never a
limit, even when its text mentions one: no wait can make it succeed.

**Pause and resume.** On `limit_hit` the task enters `paused_by_limit`. If
switching is allowed the engine picks another model at once (skipping models
already tried) and continues with a handoff brief. If the model was forced
and switching is not allowed the task waits: the engine re-checks provider
status every `resume_poll_interval` (default 30s) and resumes automatically
when the model is available again; `resume_task` wakes it immediately,
optionally forcing another model.

**Provider queues.** Each configured model may declare `max_concurrent`.
The engine holds a slot in that model's queue for the duration of a worker
execution; 0 (the default) means unlimited, so concurrency stays bounded
only by provider quotas as the architecture requires.

## Consequences

- Handoff tests with a scripted provider prove the flow without real quota.
- A provider that fails silently (no rate-limit signal) produces `failed`,
  never an endless handoff loop; a task stops switching after every
  configured model was tried.
