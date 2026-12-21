# ADR-0014: Run directory sweep

Date: 2026-12-19. Status: superseded by [ADR-0020](0020-shared-state-between-server-processes.md).

## Context

`~/.aurora-dispatch/runs` accumulated six leftover directories from past
runs. Diagnosis: run directories are removed by the task goroutine's
cleanup path, but that path never runs when the whole process exits before
a task finishes — exactly what happened when a test harness killed the
server process mid-task. A hard kill always bypasses deferred cleanup, so
leaks were inevitable without a second line of defense.

## Decision

- **Root cause fix.** The server now shuts the engine down on exit: when
  the serve context ends (SIGINT/SIGTERM, stdio close), the engine cancels
  its task goroutines and waits up to 10 seconds for their cleanup to run.
- **Startup sweep.** At startup the server removes every entry under
  `runs/` that is not tied to an active task. At startup no task of this
  process is active, so the sweep deletes exactly the leaks of previous
  processes; the `active` set protects against a future multi-process
  layout. Sweeping is logged at info with the removed count.
- **Tests.** A scratch test proves stale directories are swept and active
  ones are kept.

## Consequences

- `runs/` stays empty in normal operation and self-heals after crashes.
- Run directories must only ever contain ephemeral per-task data, which is
  already the rule.
