# ADR-0028: A provider failure is retried before the task fails

Date: 2026-12-22. Status: accepted. Extends [ADR-0017](0017-worker-reliability.md).

## Context

A task failed for good when its provider had a passing problem: a connection closed in the middle of a request, a 5xx answer, a response the provider blocked. The work was lost for the caller although another attempt, on the same model or another, would likely have worked.

## Decision

- **Runners classify.** An outcome says whether it failed because of the provider or the connection (`Transient`). The rules live in one adapter package shared by the runners: 408 and 5xx statuses, known connection errors and blocked responses. Other 4xx errors, limits, cancels, timeouts and unexplained exits are not transient.
- **Retry, then switch.** The first failure on a model waits 10 seconds and runs it again. A second one in a row excludes the model for this task and hands off, recorded like a handoff after a limit.
- **Bounded, and no waiting.** A task fails after 4 such attempts in total, or at once when no model can take it. A forced model that may not switch fails after its second failure.
- **This task only.** The model is not rested: one broken request says little about the next task.

## Consequences

- A retry is a new worker with the handoff brief from the checkpoint. It costs quota again; files, diffs and usage of every attempt stay in the result.
- The count of failures is not stored, so a resumed task starts it again.
- An error the rules do not know still fails the task, as before.
