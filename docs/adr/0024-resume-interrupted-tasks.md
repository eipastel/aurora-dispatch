# ADR-0024: Resume interrupted tasks

Date: 2026-12-21. Status: accepted.

## Context

An agent session owns its server process, and closing the session stops the server with every task it runs. Those tasks ended as `cancelled` with the summary "Task cancelled by the supervisor", which nobody had asked for, or as `failed` when the process was killed (ADR-0020). Either way the checkpoint was deleted, so hours of paid work had to start again, although a task paused by a limit already continues from its checkpoint.

## Decision

- **State.** A new state, `interrupted`, says that the process running the task stopped. The owner stores it while it shuts down; maintenance of another process stores it when the owner died. A task somebody asked to cancel still becomes `cancelled`.
- **No one works on it.** `wait_tasks` and `get_result` treat it as finished, so an agent never waits for a task that cannot end. It does not count in a model's track record.
- **What is kept.** The newest checkpoint is copied from the run directory to the store before the directory is removed. It is purged together with the partial result bundle, when the retention ends.
- **Resume.** `resume_task` accepts interrupted tasks and runs them in the process that received the call, under the same id: the worker gets the handoff brief built from the checkpoint, and files, diff and usage of the earlier attempts stay in the result. After the retention the task can still be resumed, but its worker only has the workspace to go by.
- **One winner.** The store replaces the record only while it is still `interrupted` (`ReplaceTask`), so two sessions never resume the same task.
- **Never automatic.** A new server does not resume tasks by itself: it spends the user's quota and changes files, and the reason to close the session may have been the task.

## Consequences

- `interrupted` is a new value in the public contract. An agent that knew only the older final states sees it in `wait_tasks` as not pending.
- A session still running an older version does not know the state: its `wait_tasks` keeps such a task pending until its own timeout.
- An interrupted task is written to the history when it stops and again when it ends.
- A process frozen long enough to be taken for dead may still finish a task that was already resumed elsewhere, as ADR-0020 accepts for its tasks.
