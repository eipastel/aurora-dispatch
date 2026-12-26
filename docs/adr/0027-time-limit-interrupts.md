# ADR-0027: The time limit interrupts a task instead of failing it

Date: 2026-12-22. Status: accepted. Extends [ADR-0024](0024-resume-interrupted-tasks.md). Since 2026-12-26 the default is 4 hours instead of one: it cut 33 recorded tasks that were working, and a worker that hangs is stopped much earlier ([ADR-0029](0029-stalled-workers.md)). The worker is told its limit.

## Context

A worker run is stopped after one hour so a runaway task cannot burn quota. The limit was the same for every task, fixed for workers of `claude` accounts, and reaching it failed the task: the checkpoint was deleted and the work had to start again, although the worker was usually doing well on a task that was simply large. A task interrupted by a closed session could already continue.

## Decision

- **Per task.** `submit_task` takes `time_limit_seconds`, at most 24 hours. Without it the configured default applies, now to every kind of worker.
- **Per run, not per task.** The limit exists to stop a runaway worker, so a handoff and a resume start a new run with the full limit.
- **Interrupted, not failed.** Runners report `timed_out` and the engine stores `interrupted` with the reason. The checkpoint and the partial result are kept and `resume_task` continues the task. No new state: for a caller both cases mean "nobody works on it, it can go on".
- **Not automatic.** The caller decides whether the task deserves another run, because only the caller can tell a large task from a runaway one.

## Consequences

- Callers that looked for `failed` after a timeout find `interrupted`.
- A timeout no longer counts against the model in its track record.
- A server of an older version that shares the store ignores the limit of a task it resumes and uses its own.
