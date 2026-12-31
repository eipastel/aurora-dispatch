# ADR-0033: Roles are specialists that know the project

Date: 2026-12-31. Status: accepted. Extends [ADR-0030](0030-worker-rules-on-top-of-the-harness-prompt.md).

## Context

303 tasks recorded on two days all set a `role`, but a role was only three to five lines of method. Workers could also miss what the project documents:

- The Claude Code runner turns skills and project settings off, so that a user's own setup cannot change a worker. The project's skills were lost with them.
- The rules named only `AGENTS.md` or `CLAUDE.md` at the root. Instructions inside a folder, design rules and architecture documents were found by luck.
- Nothing said what to do when something goes wrong, except not to stop early.

28 of 30 `tester` tasks had `testing: none`, which forbids running tests. The one that failed named that contradiction as the reason.

## Decision

- **A role is a specialist.** Each one says how to understand the task, how to do the work and what a finished job looks like. The names stay `coder`, `reviewer`, `tester` and `writer`, so callers change nothing.
- **The server finds the project's guide.** Before each run, `core.ProjectReader` lists the instruction files, documents and skills (name, description, path) in the prompt. The worker chooses what to read. This works the same in every harness, costs no search and does not depend on the harness loading skills. The lists are bounded: 20 instruction files, 30 documents, 40 skills.
- **Only the project's own skills.** The user's personal ones stay out, and so do skills with `disable-model-invocation`. Skills about a process (branches, pull requests, releases) apply only when the task asks for that.
- **Adversity is a shared rule**, in `core.WorkerInstructions`: find the cause, change approach after two failures, do everything that does not need what is missing, never hide a problem.
- **`tester` with `testing: none` is refused** with `invalid_argument`, and the message says what to use.

## Consequences

- The prompt grows by the role, the rules and the list of the project.
- A caller that sent a tester with `none` now gets an error and must choose a level.
- Specialists the user defines are not part of this. They could build on the same sections.
