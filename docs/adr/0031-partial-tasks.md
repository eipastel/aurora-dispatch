# ADR-0031: Partly done tasks are partial, not failed

Date: 2026-12-26. Status: accepted. Amends [ADR-0017](0017-worker-reliability.md) and extends [ADR-0024](0024-resume-interrupted-tasks.md).

## Context

A worker that ended with `AURORA-STATUS: INCOMPLETE` failed its task. Of 51 recorded tasks that failed this way, about 40 named a check, a measurement or a test that was missing, often with the code finished and committed. `failed` told the supervisor to start over, counted against the model, and could not be resumed.

## Decision

- **State.** `partial` says that the worker delivered useful work and named what is missing. It is final for `wait_tasks` and `get_result`, and `missing` carries the worker's reason. `error` stays empty.
- **Resume.** `resume_task` accepts it. The next worker gets the checkpoint and what was missing, and files and usage of both runs stay in the result. The checkpoint is kept as long as the result.
- **Blocked.** A worker that could not deliver anything useful ends with `AURORA-STATUS: BLOCKED` and its task is `failed`, as before.
- **Track record.** A partial task counts neither for nor against its model.

## Consequences

- `partial` is a new value in the public contract. A session that still runs an older server does not know it: its `wait_tasks` keeps such a task pending until its own timeout, as happened with `interrupted`.
- An older server also leaves a partial task out when it cleans the queues and checkpoints of finished tasks. A newer one does it later.
