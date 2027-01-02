# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Each release's notes on GitHub are
the matching section of this file (see [docs/releasing.md](docs/releasing.md)).

## [Unreleased]

## [0.1.12] - 2027-01-02

Versions 0.1.10 and 0.1.11 install this one within 6 hours of use. Run `aurora-dispatch update` to get it now. From it on, updates arrive at once.

### Changed

- New releases arrive at once: a server checks when it starts and every 5 minutes, instead of every 6 hours, and a session that starts after a release already runs it. `"auto_update": false` still turns this off.
- A shared server (`-http`) changes to the installed version by itself once it has no task left.

## [0.1.11] - 2027-01-02

### Added

- `aurora-dispatch -http 127.0.0.1:4517` serves every agent session from one process instead of one per session.

## [0.1.10] - 2026-12-31

Install this version by hand once. From it on, aurora-dispatch updates itself unless you set `"auto_update": false`.

### Added

- aurora-dispatch updates itself: a running server installs new releases, checked against their checksum, at most every 6 hours. Open sessions keep their version and are told to open a new one. `"auto_update": false` in the configuration turns it off.
- `aurora-dispatch update` installs the latest release at once.
- Workers see what the project documents: its instruction files, also inside folders and above the workspace, its documents and its skills. Before, workers on Claude accounts could not use the project's skills.

### Changed

- The roles `coder`, `reviewer`, `tester` and `writer` are specialists: each one studies the project, reuses what exists, does its kind of work with a method and checks the result before it finishes.
- Workers are told how to deal with problems: find the cause, change approach after two failures, do everything that does not need what is missing, and never hide a problem.
- `submit_task` refuses a `tester` with `testing: none`, which could not run any test. Use `focused` or `full`.

## [0.1.9] - 2026-12-26

This version changes how workers behave and adds a task state. After updating, open new agent sessions once their running tasks are finished: a session that still runs an older server does not know the state `partial` and keeps waiting for such a task.

### Added

- `submit_task` takes `role` (`coder`, `reviewer`, `tester`, `writer`), a working method for the worker. Without it the role follows from `output`.
- `submit_task` takes `testing` (`none`, `build`, `focused`, `full`), so writing code does not have to wait for test suites. Checks always come after everything is written.
- `files_changed` also lists what changed through shell commands and commits, in workspaces that are git repositories. `source: "git"` marks those entries, because another session in the same workspace may have made them.
- `wait_tasks` returns `update_notice` too, so a long session that submits nothing new still learns that its server is outdated.

### Changed

- Workers keep the system prompt of their harness (opencode or Claude Code), and aurora-dispatch's rules are added to it. Before, our prompt replaced it.
- A task whose worker delivered useful work but reports something missing is `partial`, with the reason in `missing`, and `resume_task` continues it. Before, it was `failed`. A worker that could deliver nothing still fails the task.
- Workers read the project's `AGENTS.md`, or `CLAUDE.md`, by themselves, never run `git stash` or similar commands, and commit or push only when asked. Instructions no longer need to repeat it; ask for a commit when you want one.
- One worker run may take 4 hours by default instead of one, and the worker is told its limit. `opencode.task_timeout_seconds` and `time_limit_seconds` still set it.
- A task without `difficulty_hint` counts as `medium` at least. Before, a short text in any language could send a large task to the weakest model.

### Fixed

- Workers were told to create no file at all when a task listed no `deliverables`. They now create the files the task needs, and still no reports or notes.

## [0.1.8] - 2026-12-22

After updating, open new agent sessions before you add a manual model: a session that was already open ignores `manual`, can still route tasks to that model, and may drop the setting when it saves the configuration.

### Added

- A model can be `manual` (`add_model`, or `models add --manual`): the router never picks it, not even when every other model is at its limit, and it runs only the tasks that force it with `model`.

## [0.1.7] - 2026-12-22

Only the install scripts changed; the server works the same. If tasks fail because opencode is missing, run the install command again.

### Added

- `install.ps1` and `install.sh` also install [opencode](https://opencode.ai), the worker harness, when it is missing. If that fails, the installation still completes and says what to do.

## [0.1.6] - 2026-12-22

After updating, open new agent sessions once their running tasks are finished: an open session keeps the older server.

### Changed

- `setup_status` and `list_models` answer at once with the last known state instead of waiting for account usage to be read; a capped account not read yet shows `checking`. Routing still waits for the reading.

## [0.1.5] - 2026-12-22

This patch changes how some things behave: a task that reaches its time limit becomes `interrupted` instead of `failed`, a worker that prints nothing for 20 minutes is stopped, and `opencode.task_timeout_seconds` also applies to `claude` accounts. If your workers run single commands longer than 20 minutes, raise `opencode.stall_timeout_seconds`. After updating, open new agent sessions once their running tasks are finished: an open session keeps the older server.

### Added

- `submit_task` and `setup_status` say in `update_notice` when the session still runs an older server than the one installed, so the agent can ask you to open a new session. It works for updates made after this version.
- `submit_task` takes `time_limit_seconds`, up to 24 hours, for tasks that need more or less than the default hour.
- A worker that prints nothing for 20 minutes (`opencode.stall_timeout_seconds`) is stopped and another model takes over; when none can, the task becomes `interrupted`.

### Changed

- A task that reaches its time limit becomes `interrupted` instead of `failed`: it keeps its checkpoint and `resume_task` continues it.
- `opencode.task_timeout_seconds` also applies to the workers of `claude` accounts. Before, they always had one hour.

### Fixed

- A change of models, keys, usage caps or plans reaches every open session at its next tool call. Before, a session kept the configuration it started with: a model added elsewhere was "not configured" for `submit_task` and "already configured" for `add_model`.
- A passing problem of a provider or of the connection (a 5xx answer, a dropped connection, a blocked response) no longer fails a task at once: it runs again, on another model after a second failure in a row, for at most 4 attempts.

## [0.1.4] - 2026-12-21

This patch changes how some things behave: `get_result` returns the diff and the document contents only when asked with `include`, tasks have a new state `interrupted`, a worker that says nothing at the end fails its task, and `-state-dir` alone also selects the configuration. After updating, open new agent sessions: a session that still runs an older server does not know the state `interrupted`.

### Added

- Closing a session no longer loses its running tasks. They become `interrupted`, keep their last checkpoint and partial result, and `resume_task` continues them from any session. Before, they ended as `cancelled` "by the supervisor", or as `failed` when the server was killed.

### Changed

- `-state-dir` without `-config` uses the `config.json` of that directory, in the server and in every subcommand; pass `-config` to keep using another file. Before, the server read and changed the main configuration, and `models` read one file and wrote another.
- A worker that ends without any final message fails its task. Before, it counted as completed.
- `get_result` returns the diff and the document contents only when asked with `include`, cut at 50,000 bytes each. Without it, it returns their sizes. Before, the content of every new file came twice, without a limit, and could fill the calling agent's context.

### Fixed

- Changing the configuration from several calls or sessions at once, for example adding three models in parallel, no longer loses changes.
- An error that waiting cannot solve, such as a context that is too long, fails the task instead of being taken for a usage limit and tried again forever.
- A task below every model's difficulty range goes to the nearest model, not to the strongest one.
- An `opencode.json` edited while a task runs in its workspace is saved, and the task's summary says where.
- Workers on a Claude Code installed with npm on Windows get all their instructions and flags.
- The result of a failed, cancelled or timed-out task keeps the files, the diff and the worker's last message.
- Files changed with opencode's `patch` tool, which OpenAI models use, appear in the result; edits that failed no longer do.
- `documents` in the result no longer shows the old content of a file that the worker wrote and then edited. Such a file is only listed in `files_changed`.
- A process that a worker started and forgot, for example a development server, no longer holds the finished task until the time limit: after 10 seconds it is stopped and the task ends.

## [0.1.3] - 2026-12-21

After updating, open new agent sessions: a session that still runs an older server does not share its limits or obey cancel requests. `list_tasks` now returns only the newest 20 tasks unless `limit` is given.

### Added

- `aurora-dispatch install`, `uninstall` and `doctor`: register the server with Claude Code, Codex, opencode and Cursor, undo it, and find out what is missing ([ADR-0023](docs/adr/0023-agent-installer.md)).
- An installation guide for AI agents ([docs/install-for-agents.md](docs/install-for-agents.md)) and an `llms.txt`, so an agent that is given the repository can set it up.
- `list_models` shows how the recent tasks of each model ended.

### Changed

- `max_concurrent` and the rest of a model or account that hit its limit now hold across every open session, not per session ([ADR-0022](docs/adr/0022-shared-model-limits-and-remote-cancel.md)).
- `cancel_task` works for the tasks of any session, and closes the ones whose server is gone.
- `difficulty_hint` is used as the difficulty instead of moving a guess by one level. Without it, listed steps count too, in any language.
- A model that failed most of its recent tasks of one difficulty is used for it only when no other model can.
- `list_tasks` returns the newest 20 tasks and the total; pass `limit` (up to 200) for more. It used to return every task ever run.

### Fixed

- Updating twice on Windows while agent sessions stay open no longer fails with "file already exists".
- A worker can no longer start aurora-dispatch and delegate its own task again when the server is registered with the worker's harness.

## [0.1.2] - 2026-12-21

Update every running server: close the agent sessions that still use an older version, because an older server deletes the runs of the others when it starts.

### Fixed

- Several server processes (one per agent session) can share one state directory: task ids are unique across them, a starting server no longer deletes the runs of the others, and the tasks of a server that stopped end as `failed` about two minutes later instead of staying open forever ([ADR-0020](docs/adr/0020-shared-state-between-server-processes.md)).
- Cancelled and shut-down tasks reach their final state with the SQLite store instead of staying `running`.
- A model that hit its limit is used again by the same task once its quota returns, and `resume_task` retries it. Before, a task with a single model stayed paused forever.
- The workspace's own `opencode.json` survives a killed server and two servers working in the same workspace ([ADR-0021](docs/adr/0021-durable-harness-config-backup.md)).
- Tasks checking a usage cap at the same time share one paid reading per account instead of making one each.
- A very long output line of a worker no longer stalls the task until its time limit.
- `history_retention_days` is applied, and expired results and the checkpoints of finished tasks are deleted from the database.
- `get_result` works as soon as a task is reported finished.
- Shortened texts no longer end in half a character.

### Changed

- A state database that cannot be opened stops the server with an error instead of silently keeping tasks in memory.
- Release binaries are built with Go 1.26.12, which fixes known vulnerabilities of the standard library.

### Removed

- The `opencode.startup_timeout_seconds` option, which had no effect. Configuration files that still set it load as before.

## [0.1.1] - 2026-12-20

### Fixed

- The ChatGPT usage cap (`type: "codex"`) read a stale snapshot, so work done outside the Codex CLI was invisible and the cap never triggered. The usage is now measured with one tiny `codex exec` request at most every 30 minutes; an account that is already out of usage reads as 100%.
- When a subscription account reports its usage limit (`provider.chatgpt-limit`, Claude limits), every model of that provider rests for `account_limit_cooldown_minutes` (default 60) instead of only the model that ran, so tasks stop wasting attempts on sibling models of the same exhausted account.

### Added

- One-command install and update: `install.ps1` (Windows) and `install.sh` (macOS and Linux) download the latest release, verify its checksum, install it and register the MCP server with Claude Code.

## [0.1.0] - 2026-12-20

First public release.

### Added

- MCP server over stdio that lets an agent delegate tasks to background workers: `submit_task`, `wait_tasks`, `get_result`, `get_task`, `list_tasks`, `cancel_task`, `resume_task`, `list_models` and `get_usage`.
- Difficulty estimation and routing to the first configured model that covers it, with forced models and automatic fallback.
- Handoff between models: workers keep a checkpoint, and a task that hits a model's limit continues on another model from that checkpoint instead of restarting.
- opencode worker runner and a Claude Code runner for subscription accounts, with the worker instructions shared between them.
- Key pools: several API keys per provider, rotated, with rate-limited keys resting.
- Hard usage caps for subscription accounts (session and weekly windows, Claude and Codex) and for prepaid credit plans, enforced even when a task forces a model.
- Usage reported in each provider's billing terms: `get_usage` explains how much of a credit plan or subscription was used, instead of a misleading zero dollars.
- Configuration through MCP tools (`setup_status`, `discover_models`, `add_model`, `set_credentials`, `set_account_cap`, `set_plan` and their removals), applied to the running server. No secret is ever accepted by a tool.
- Parallel tasks with no worker cap, per-provider queues, cancellation that stops the whole worker process tree, and no leftover files in workspaces.
- SQLite state with versioned migrations (pure Go, no CGO) and a task history.
- A shared cooldown so parallel tasks skip a model that just hit its limit.
- Workers end with an `AURORA-STATUS` line, so a worker that gave up is a failed task and not a success.

### Fixed

- A final provider error event (for example a free tier running out) is recognised as a limit and handed off, and any other error explains the failure.
- Protected paths are read-only for workers, not off limits.

[Unreleased]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.12...HEAD
[0.1.12]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.11...v0.1.12
[0.1.11]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.10...v0.1.11
[0.1.10]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.9...v0.1.10
[0.1.9]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.8...v0.1.9
[0.1.8]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/eipastel/aurora-dispatch/releases/tag/v0.1.0
