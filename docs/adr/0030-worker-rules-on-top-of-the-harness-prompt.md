# ADR-0030: Worker rules on top of the harness's own prompt

Date: 2026-12-26. Status: accepted. Replaces the "replacing the default instructions" part of [ADR-0002](0002-opencode-integration.md), amends [ADR-0008](0008-no-report-files.md) and [ADR-0015](0015-key-pools-and-usage-caps.md).

## Context

Our worker prompt replaced the one of the harness. It said how to behave as a delegated worker, but nothing about writing code: following the project's style, using the tools well, reviewing the result. The harness's prompt has exactly that, kept up to date by its authors and tuned per model.

268 recorded tasks showed three more problems:

- The rules forbade creating any file that was not a declared deliverable, while only 5 tasks declared any. Workers had to disobey to do their job.
- Workers spent most of their time in test suites, waiting for each other on one machine. Nothing let the supervisor say "write it, I test later" except prose that the project's own instructions contradicted.
- Supervisors repeated the same rules in almost every task: read `AGENTS.md` (199 tasks), no `git stash` (75).

## Decision

- **Add, never replace.** `core.WorkerInstructions` holds only what being a delegated worker changes, and says which instruction wins: these rules, the task, the project's instructions, the rest.
  - Claude Code: `--append-system-prompt-file`. Its automatic memory is turned off, because a worker leaves nothing behind.
  - opencode: the `instructions` list of the per-run `opencode.json` names a file with the rules, and the agent has no `system` field. Verified on opencode v2.6.4: the default prompt stays, the rules are obeyed, and the file may be outside the workspace. It lives in the state directory, named by a hash of its content, because parallel tasks share one `opencode.json`.
- **What differs per task goes in the user prompt**: the role, the testing level and the time limit.
- **Roles.** `role` is `coder`, `reviewer`, `tester` or `writer`, a short working method each. Without it the role follows from `output`. A role does not choose the model: the difficulty does.
- **Testing levels.** `testing` is `none`, `build`, `focused` (default) or `full`, always after everything is written. A check the level leaves out is not missing work, and the level wins over the project's instructions.
- **Files.** A worker creates the files the task needs. Reports, notes, logs and unrequested documents stay forbidden. `deliverables` names files that must exist at exact paths.
- **Project rules.** Every worker reads the workspace's `AGENTS.md`, or `CLAUDE.md`, by itself. Rules for every task of a project belong there; aurora-dispatch keeps no rule store of its own.
- **Shared workspaces.** The rules forbid commands that destroy the work of others, such as `git stash`, and commits or pushes nobody asked for.

## Consequences

- Each run carries the harness's prompt too: about 700 more tokens in a small opencode test, mostly read from the prompt cache afterwards.
- A harness update can change how workers behave. That is the point, and also a risk the previous design did not have.
- The MCP instructions tell supervisors what not to repeat.
