# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/). Each release's notes on GitHub are
the matching section of this file (see [docs/releasing.md](docs/releasing.md)).

## [Unreleased]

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

[Unreleased]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/eipastel/aurora-dispatch/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/eipastel/aurora-dispatch/releases/tag/v0.1.0
