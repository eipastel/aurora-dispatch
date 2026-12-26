# ADR-0008: No report files in workspaces

Date: 2026-12-19. Status: accepted, amended by [ADR-0030](0030-worker-rules-on-top-of-the-harness-prompt.md): the worker creates the files the task needs; reports and notes stay forbidden.

## Context

Workers sometimes answered "where should the summary go" by creating
summary, report or notes files in the workspace. Those files are not the
product of the task: they are junk that the workspace must not contain, and
the supervisor already receives the summary through `get_result`.

## Decision

- The worker instructions explicitly forbid creating any file the task did
  not list as a deliverable — including markdown summaries, reports, notes,
  logs and scratch files. The summary is returned only through the final
  message, which the result bundle carries.
- `submit_task`'s tool description and the `deliverables` field description
  say the same: deliverables are only for files that are the real product of
  the task.
- `docs/usage-for-agents.md` provides a ready-to-paste instruction block for
  supervisor agents covering delegation, wording, `wait_tasks` and
  `get_result`.

## Consequences

- Workspaces end with the deliverables and nothing else.
- Deliberate documentation products (a task that is "write the README")
  remain deliverables like any other file.
