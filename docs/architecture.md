# Architecture

aurora-dispatch follows ports and adapters (hexagonal architecture). The core holds the behavior. Everything that touches the outside world is an adapter behind an interface, so any piece can be swapped without changing the core.

## Layout

```
cmd/aurora-dispatch/        composition root: wires adapters into the core, nothing else
internal/
  core/                   domain types, ports (interfaces) and use cases; no outward imports
    task/                 task model, lifecycle, checkpoints
    routing/              difficulty estimation and model selection
    handoff/              continuing a task on another model after a limit is hit
  adapters/               implementations of the core's ports
    mcp/                  MCP server: tools mapped to use cases
    provider/<name>/      one package per AI provider
    runner/<name>/        worker harness (opencode, claudecode, fake)
    runner/proc, lines/   process trees and output reading for harnesses
    runner/configbackup/  durable backup of files a run replaces
    store/<name>/         task state storage
    gitchanges/           files changed during a run, from git
    history/              standardized task history writer
    scratch/              runtime directory and cleanup
    credentials/          API key pool
    projectguide/         a project's instructions, documents and skills
    selfupdate/           installs newer releases
    installed/            notices that the server's binary was updated
    usagecap/             subscription usage and hard caps
  setup/                  configuration changes while the server runs
  usageplan/              usage in each provider's billing terms
  cli/                    local subcommands: models, usage, history
  platform/               configuration and logging setup
docs/                     this file and docs/adr/ (decision records)
examples/                 usage examples
```

The dependency rule: `adapters → core`, never the reverse. Ports live in the core next to the use case that consumes them.

## Components

| Component | Role |
|---|---|
| MCP adapter | Exposes tools: submit task, get status, get result, cancel, get usage, list models and limits. |
| Routing | Checks the caller's suggested difficulty, picks a model. A model forced by the caller always wins. |
| Provider | Connects one AI. Reports models, remaining quota and availability. |
| Runner | Starts a worker with our rules on top of the harness's own prompt, confined to the workspace. |
| Change tracker | Lists what changed in the workspace during a run, also through shell commands. |
| Project reader | Lists what the project documents (instructions, documents, skills) for the worker's prompt. |
| Updater | Replaces the server's binary with a newer release. |
| Store | Persists task state, checkpoints, results and the usage ledger. |
| History | Writes the standardized task history outside any workspace. |
| Scratch | Owns all runtime files outside the workspace and removes them when the task ends. |

## Task lifecycle

`queued → running → (paused_by_limit → running)* → completed | partial (→ queued) | failed | cancelled | interrupted (→ queued)`

A call to submit returns a task id immediately. The caller polls status or waits for results, so many tasks run in parallel without blocking.

## Continuing after a limit

1. The worker writes checkpoints while running: plan, finished steps, files changed, what remains.
2. On a limit signal the task becomes `paused_by_limit`.
3. Routing picks another model (unless the caller forced one and did not allow a switch, in which case the task waits).
4. A new worker starts in the same workspace with a handoff brief built from the checkpoints and continues from where the previous one stopped.

## Concurrency

There is no cap on workers. Provider quotas are the only limit, unless a model sets `max_concurrent`, which queues tasks per model (not per provider), first come, first served across every server process. Queues, model cooldowns and cancel requests live in the store, so all sessions see the same ones ([ADR-0022](adr/0022-shared-model-limits-and-remote-cancel.md)). Several tasks may run in parallel in the same workspace; the caller coordinates them through the task instructions, listing protected paths and each task's own files ([ADR-0012](adr/0012-parallel-same-workspace.md)).

## Clean runs

Runtime state lives in `~/.aurora-dispatch/runs/<task-id>` and is deleted when the task ends, on success, failure and cancellation. The workspace only receives what the task needs: the worker rules forbid summary, report or note files ([ADR-0008](adr/0008-no-report-files.md)). aurora-dispatch never reverts or otherwise touches the workspace after a task ends, because other sessions may be working in it ([ADR-0011](adr/0011-remove-guard-revert.md)). Run directories leaked by a process that died mid-task are removed by another server's maintenance pass, which also fails their tasks ([ADR-0020](adr/0020-shared-state-between-server-processes.md)). The opencode harness replaces `opencode.json` while a task runs; the original is backed up outside the workspace and restored even after a killed process ([ADR-0021](adr/0021-durable-harness-config-backup.md)).

## Local storage

The state directory (default `~/.aurora-dispatch/`) holds the operator configuration, the versioned SQLite store with the append-only usage ledger, the rotating structured log, the task history and the ephemeral run directories. The layout, migrations and retention settings are specified in [ADR-0010](adr/0010-storage-layout.md).

## Installer

`aurora-dispatch install`, `uninstall` and `doctor` register the MCP server with the AI agents on the machine. The core defines only the `Installer` port; each agent has an adapter in `internal/adapters/installer/<agent>`, composed in `cmd/aurora-dispatch`. They run only on those explicit commands, never during normal operation ([ADR-0023](adr/0023-agent-installer.md)).

## Updates

A server installs newer releases over its own binary, when it starts and every 5 minutes while it runs; new sessions use them ([ADR-0034](adr/0034-automatic-updates.md), [ADR-0036](adr/0036-immediate-updates.md)).

## Open decisions

Settled and recorded as ADRs in [`docs/adr/`](adr/):

- Isolation: workers act directly on the workspace; protected paths and change tracking are best effort, communicated through the worker's instructions, its harness events and git ([ADR-0032](adr/0032-changes-from-git.md), [ADR-0011](adr/0011-remove-guard-revert.md), superseding [ADR-0004](adr/0004-workspace-snapshot-and-revert-policy.md)).
- Worker rules, specialists and the project's guide: [ADR-0030](adr/0030-worker-rules-on-top-of-the-harness-prompt.md), [ADR-0033](adr/0033-native-specialists.md).
- State storage: SQLite with a pure-Go driver, schema-versioned under `~/.aurora-dispatch/state/` ([ADR-0001](adr/0001-roadmap-defaults.md), [ADR-0010](adr/0010-storage-layout.md)).
- MCP transport: stdio by default, or one shared HTTP server for every session, over the official Go SDK ([ADR-0001](adr/0001-roadmap-defaults.md), [ADR-0035](adr/0035-one-server-for-every-session.md)).
- Harness integration, checkpoints and limit detection: [ADR-0002](adr/0002-opencode-integration.md), [ADR-0003](adr/0003-checkpoints-and-limit-detection.md).
- Difficulty estimation and model selection: [ADR-0005](adr/0005-difficulty-estimation.md).
