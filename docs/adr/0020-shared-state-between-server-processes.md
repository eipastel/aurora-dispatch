# ADR-0020: State shared between server processes

Date: 2026-12-21. Status: accepted, extended by [ADR-0022](0022-shared-model-limits-and-remote-cancel.md), which lets any process cancel a task, and by [ADR-0024](0024-resume-interrupted-tasks.md), which makes the tasks of a dead server `interrupted` instead of `failed`. Supersedes the startup sweep of [ADR-0014](0014-run-directory-sweep.md).

## Context

Every agent session starts its own server process, and all of them share one state directory: the SQLite database, `runs/<task-id>` and the history. Parts of the code assumed a single process:

- Task ids were a second plus a per-process sequence, so two processes accepting a task in the same second produced the same id and one record overwrote the other.
- The startup sweep removed every run directory, including the ones with the live checkpoints of other running servers.
- Tasks of a server that died stayed non-final forever, so `wait_tasks` never saw them end.

## Decision

- **Ids.** A task id carries a random part drawn once per process from `crypto/rand`: `t_<UTC timestamp><sequence>_<8 hex digits>`. Ids stay sortable by time and safe as directory names.
- **Heartbeat.** The engine that owns a task changes a `heartbeat` file in its run directory every 30 seconds, for queued and paused tasks too, from one goroutine that `Shutdown` stops and waits for. It never creates a directory.
- **Maintenance.** Every process runs a pass every 30 seconds. A run of another process is stale only after this process saw the **same** heartbeat value in 4 consecutive passes. Passes are counted and clocks are not compared, so a machine that slept does not kill live tasks. Its run directory is removed and its task, if not final, becomes `failed` with an error saying the server that ran it stopped. The record is read again right before writing, so a final state is not overwritten.
- **No heartbeat.** Runs and tasks without one (older versions, or a crash before the run directory existed) are stale only when not updated for 24 hours.
- **Own tasks** are never judged.
- **Other chores** of the same pass: expired result bundles and the checkpoints of finished tasks are deleted (the last progress line is kept on the task record). The history is pruned at startup and once a day, and its index is rewritten only when something expired.
- **Store.** Every SQLite connection sets `busy_timeout` before using the WAL journal. A database that cannot be opened stops the server instead of falling back to memory.
- **Cancel** works only in the process that owns the task; other processes answer `invalid_state` and say so.

## Consequences

- A dead server's tasks end as `failed` about two minutes later, as long as another server is running; otherwise at the next one.
- An older version running beside this one writes no heartbeat: a task of its that stays untouched for 24 hours is failed.
- Two processes may abandon the same task in the same pass and both append a history line.
- A process frozen for longer than four passes of another one (a debugger, a suspended process) loses its tasks.
