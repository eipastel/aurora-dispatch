# ADR-0029: Stalled workers

Date: 2026-12-22. Status: accepted. Extends [ADR-0027](0027-time-limit-interrupts.md).

## Context

A worker sometimes hangs without printing anything: a model did nothing for 55 minutes on a task another finished in one. Only the time limit, one hour by default, stopped it.

## Decision

- **Runners watch the output.** Both stop a worker that prints nothing for `opencode.stall_timeout_seconds` (default 1200, 0 disables) and report it as `Stalled`, never as `Transient`. A cancellation, a limit already seen and the time limit come first.
- **Switch at once.** The engine excludes the model for the rest of the task, without a second try, and hands off with the stall as the reason. The model is not rested for other tasks.
- **Bounded, and resumable.** Stalls and provider failures ([ADR-0028](0028-retry-provider-failures.md)) share the cap of 4 attempts. At the cap, or when no model can take the task, a stall leaves it `interrupted`, so `resume_task` continues it, on another model if the caller chooses.

## Consequences

- A harness reports a command only when it ends, so a command longer than the timeout looks like a stall. The default is long for that reason.
- A hung attempt costs up to the whole timeout, and the next one costs quota again.
