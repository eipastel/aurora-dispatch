# ADR-0012: Parallel tasks in the same workspace

Date: 2026-12-19. Status: accepted.

## Context

Tasks on the same workspace were serialized with a per-workspace lock so
their outputs could be reverted deterministically. With reverts removed
(ADR-0011) the lock no longer protects anything: serialization mainly adds
latency, and the lock itself could deadlock large batches of same-workspace
tasks.

## Decision

- Per-workspace task serialization is removed. Several tasks may run in
  parallel in the same workspace.
- The caller coordinates concurrent tasks: each task's instructions state
  which paths are its own to change and which paths to avoid
  (`protected_paths`, communicated to the worker through instructions per
  ADR-0011).
- There is still no worker-count limit; only provider queues
  (`max_concurrent`, ADR-0005's selection policy) limit throughput.

## Consequences

- The guard package is deleted from the core.
- Simultaneous same-workspace tasks are covered by an engine test proving
  neither blocks the other.
