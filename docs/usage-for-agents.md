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
- Set `role`: `coder`, `reviewer`, `tester` or `writer`. Each is a specialist
  that studies the project, does that kind of work and checks it.
- Set `testing`: `none`, `build`, `focused` (default) or `full`. Writing code
  must not wait for tests: when several workers write code at once, use `none`
  or `build`, and run the tests once when all of them are done, yourself or
  with one `tester` task. A tester needs `focused` or `full`: with `none` it is
  refused. The level wins over your text, so do not ask for a check it forbids.
- Do not repeat what every worker is already told: read and follow the
  project's `AGENTS.md` or `CLAUDE.md`, its documents and skills, reuse what
  exists, ask no questions, write no report
  files, leave the work of others alone (no `git stash`), commit or push only
  when asked. Rules for every task of a project belong in its `AGENTS.md`.
  Ask for a commit in the instructions when you want one.
- Write the task in the instructions instead of pointing to a file with it.
- A worker writes only inside its workspace, so do not ask for files outside it.
  Prepare what a new worktree needs (dependencies, imported assets) before you
  submit a task that builds or tests there.
- One run may take 4 hours by default; set `time_limit_seconds` for more or
  less.
- List `deliverables` only when a file must exist at an exact path. They are
  never a report of what was done: `get_result` already returns the summary,
  the changed files and, on request, a diff.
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
   `files_changed` (`source: "git"` marks what only git noticed, which another
   session in the same workspace may have made), usage
   (tokens, steps, cost) and the handoff history. Read the files you need in
   the workspace; `include: ["diff"]` or `["documents"]` returns their
   contents too, at the cost of your context.
5. `cancel_task` stops a task you no longer want. A paused task
   (`paused_by_limit`) resumes automatically when quota returns, or with
   `resume_task` on the model of your choice.
6. A `partial` task delivered useful work and says in `missing` what is left.
   Check the work, then accept it, finish it yourself, or call `resume_task`
   to have a worker do only the rest. Do not submit it again from the start.
7. Closing the session interrupts its running tasks, and so does reaching
   the time limit. They keep their
   progress: `list_tasks` with `state: interrupted` finds them, and
   `resume_task` continues one from its last checkpoint, from any session.

Never ask the worker to write its summary to a file. If a result is missing
something, submit a follow-up task with the missing scope instead of
arguing with a finished one.
