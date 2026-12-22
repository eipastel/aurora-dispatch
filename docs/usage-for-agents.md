# Usage instructions for supervisor agents

This page is a short, ready-to-paste instruction block for the agent that
uses aurora-dispatch as a supervisor: put it into your `CLAUDE.md`,
`AGENTS.md` or equivalent global instruction file.

---

## Delegating work with aurora-dispatch

aurora-dispatch runs delegated tasks inside a workspace directory with a
worker model of its choosing. Delegate when the work is self-contained,
well described and does not need your own judgment mid-flight: code with
tests, docs, refactors, research, reviews of a defined scope. Do the
planning yourself; delegate the execution.

How to word the instructions:

- State the goal, the concrete steps and the expected final state. Say which
  language, framework and file names to use, and how to verify (tests,
  builds) when relevant.
- Set `difficulty_hint` (`trivial`, `easy`, `medium`, `hard`, `critical`). It
  decides which model runs the task, and you know the task better than the
  server does.
- Set `time_limit_seconds` when the task may take more than an hour, or split
  the task.
- List `deliverables` — the files that are the real product of the task.
  Deliverables are never a report of what was done: never ask for a summary,
  report, log or notes file. `get_result` already returns the summary, the
  changed files and, on request, a diff.
- If another session is working in the same workspace, list its files under
  `protected_paths` so the worker leaves them alone. Several tasks may work
  in the same workspace at the same time; give each task its own instructions
  so they stay out of each other's way.

How to run it:

1. `submit_task` returns a `task_id` immediately. Submit several tasks and
   keep working while they run.
2. Do not end your turn while tasks run. Call `wait_tasks` with the
   `task_ids` you got from `submit_task` (`mode: any|all`, `timeout` up to
   600 seconds) and call it again while it reports `pending` tasks; it never
   fails because of a timeout. Leaving `task_ids` out only waits for tasks
   submitted through the same connection. Other sessions may share the
   store, so never wait on tasks you did not submit. The server also sends
   this rule to every agent on connection.
3. `get_task` shows progress (from the worker's checkpoint) while running.
4. `get_result` on a finished task returns the result bundle: summary,
   `files_changed` (best effort, from the worker's tool events), usage
   (tokens, steps, cost) and the handoff history. Read the files you need in
   the workspace; `include: ["diff"]` or `["documents"]` returns their
   contents too, at the cost of your context.
5. `cancel_task` stops a task you no longer want. A paused task
   (`paused_by_limit`) resumes automatically when quota returns, or with
   `resume_task` on the model of your choice.
6. Closing the session interrupts its running tasks, and so does reaching
   the time limit. They keep their
   progress: `list_tasks` with `state: interrupted` finds them, and
   `resume_task` continues one from its last checkpoint, from any session.

Never ask the worker to write its summary to a file. If a result is missing
something, submit a follow-up task with the missing scope instead of
arguing with a finished one.
