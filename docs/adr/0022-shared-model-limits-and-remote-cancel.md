# ADR-0022: Model limits and cancellation shared between server processes

Date: 2026-12-21. Status: accepted. Extends [ADR-0020](0020-shared-state-between-server-processes.md) and replaces its rule that only the owner of a task can cancel it. Amends [ADR-0005](0005-difficulty-estimation.md).

## Context

Every agent session starts its own server process. Each kept its own model queues and cooldowns in memory, so with seven sessions open `max_concurrent: 2` allowed fourteen workers, and a model that hit its limit was discovered again by every session. A task could be cancelled only from the session that submitted it, and a task whose server was gone stayed `running` for up to a day.

The router also misjudged tasks: its keywords are English, so for any other language the estimate came mostly from the length of the text, and the caller's hint moved it by one level at most.

## Decision

All of it lives in the SQLite store (schema v3), behind the `SharedState` port that `Store` embeds. No process keeps a copy.

- **Queue.** A worker attempt joins its model's queue and gets a ticket with an increasing number. It runs when fewer than `max_concurrent` earlier tickets are left, and removes its ticket when it ends. Positions only move forward, so no lock is held while waiting, and the order is first come, first served across processes. `running_tasks` in `list_models` counts the tickets, waiting ones included.
- **Rest.** A model or account that hit its limit is stored with the time it may be used again. An explicit `resume_task` that finds nothing else to run on ends every rest, for every process.
- **Cancel.** `cancel_task` for another process's task stores a request. Each process looks for requests every second while it has tasks, and stops its own. The caller waits up to 15 seconds; after that it gets the task as it is, with a `next_step`. If the owner is gone, the maintenance pass marks the task `cancelled` when it declares the run stale. Without a heartbeat to judge by, that happens one hour after the last update instead of 24, because one hour is the default limit of a worker run.
- **Dead processes.** Tickets and requests of finished tasks are deleted by the maintenance pass, which also closes the tasks of stopped servers. A killed server therefore holds its places for about two minutes.
- **Difficulty.** A `difficulty_hint` is used as the estimate: the caller read the task. Without one the heuristic also counts listed steps, which works in any language.
- **Track record.** Among the models whose range covers the task, one that failed more than half of at least 5 tasks of that difficulty in the last 7 days is passed over while another can take it. Tasks lost to a stopped server and cancelled tasks do not count. `list_models` shows the counts.
- **`list_tasks`** returns the newest 20 tasks by default (`limit` up to 200) and the `total`. It used to return all of them, which only grew.

## Consequences

- An older server beside this one neither takes tickets nor obeys cancel requests. Its database access keeps working, because v3 only adds tables.
- A waiting task notices its turn within one poll (250 ms) instead of at once.
- Agents that relied on `list_tasks` returning everything must pass `limit` or `state`.
- API key rotation and the readings of usage caps are still per process: keys are never written to the store, and caps are measured on the account itself.
