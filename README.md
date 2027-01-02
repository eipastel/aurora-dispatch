# aurora-dispatch

**AURORA**: **A**utomated **U**nified **R**outing & **O**rchestration of **R**easoning **A**gents.

An MCP server that lets an AI agent delegate tasks to workers. It estimates how hard a task is, routes it to the best available AI model, runs it inside a workspace you define, and returns the result (code, docs, research, review). When a model hits its limit, another model continues the task from the last checkpoint.

> **AI agents:** to install or set this up for a user, follow [docs/install-for-agents.md](docs/install-for-agents.md). To change the code, start at [AGENTS.md](AGENTS.md).

Or paste this into your agent:

```text
Install aurora-dispatch for me by following https://raw.githubusercontent.com/eipastel/aurora-dispatch/main/docs/install-for-agents.md
```

## Goals

- Run many tasks in parallel, with no worker limit.
- Pick the right model automatically, or let the caller force one.
- Continue a task on another model when one hits its limit.
- Respect the paths the caller marks as off-limits (communicated to the worker through its instructions; aurora-dispatch never reverts workspace changes).
- Leave no junk behind: no summary or report files, ever.
- Run several tasks in the same workspace in parallel without colliding with other sessions.

## How it works

aurora-dispatch is a ports-and-adapters Go binary. The core (`internal/core`) holds the task lifecycle, routing and handoff logic. Adapters connect it to the world:

| Adapter | Role |
|---|---|
| `adapters/mcp` | The MCP server: `submit_task`, `get_task`, `list_tasks`, `wait_tasks`, `get_result`, `cancel_task`, `resume_task`, `list_models`, `get_usage`, and the setup tools (`setup_status`, `discover_models`, `add_model`, `remove_model`, `set_credentials`, `remove_credentials`, `set_account_cap`, `remove_account_cap`, `set_plan`, `remove_plan`). |
| `adapters/runner/opencode` | Runs each task in an [opencode](https://opencode.ai) harness, with the worker rules on top of its own prompt. |
| `adapters/runner/claudecode` | Runs tasks of Claude subscription accounts with the Claude Code CLI. |
| `adapters/runner/fake` | A scripted fake worker for tests and demos without a model. |
| `adapters/provider/static` | Reports the configured models (for endpoints without quota APIs). |
| `adapters/provider/fake` | Scriptable model statuses for tests. |
| `adapters/store/sqlite` | Persistent task state (default, pure Go, no CGO). |
| `adapters/store/memory` | In-memory state for tests. |
| `adapters/scratch` | Run directories under `~/.aurora-dispatch/runs`, removed when tasks end. |
| `adapters/gitchanges` | Lists the files that changed while a task ran, from git. |
| `adapters/history` | The task history files. |
| `adapters/installer` | Registers the server with Claude Code, Codex, opencode and Cursor. |
| `adapters/credentials` | Rotates the API keys of a provider across runs. |
| `adapters/usagecap` | Reads subscription usage and enforces hard caps. |

Outside the adapters, `internal/setup` applies configuration changes to the running server and `internal/usageplan` reports usage in each provider's billing terms.

See [docs/architecture.md](docs/architecture.md) for the design and [docs/mcp-tools.md](docs/mcp-tools.md) for the tool contract.

## Install

**Windows** (PowerShell):

```powershell
irm https://thyagopastel.com/mcp/aurora-dispatch/install.ps1 | iex
```

**macOS and Linux:**

```sh
curl -fsSL https://thyagopastel.com/mcp/aurora-dispatch/install.sh | sh
```

The script downloads the latest release for your machine, verifies its checksum, installs the binary (Windows: `%LOCALAPPDATA%\aurora-dispatch\bin`, added to your PATH; macOS and Linux: `~/.local/bin`) and, when Claude Code is installed, registers the MCP server. It also installs [opencode](https://opencode.ai), the worker harness, when it is missing (Windows: with npm or winget; macOS and Linux: with opencode's own installer). Open a new Claude Code session afterwards. It then **updates itself**: a server looks for a new release when it starts and while it runs, and new sessions use it. `aurora-dispatch update` does it at once, and `"auto_update": false` in the configuration turns it off. Your settings and history in `~/.aurora-dispatch` carry over, since the config only gains optional fields and the database migrates itself. The [changelog](CHANGELOG.md) says what changed.

Prefer to do it by hand? Download the archive for your system from the [latest release](https://github.com/eipastel/aurora-dispatch/releases/latest), check it against `checksums.txt`, put `aurora-dispatch` on your `PATH` and run `claude mcp add aurora-dispatch -s user -- aurora-dispatch`. Other MCP clients run the same binary over stdio.

To use it from your other agents too, register it with every one found on the machine (Claude Code, Codex, opencode and Cursor), or name the ones you want. It shows what it will change and asks first:

```sh
aurora-dispatch install      # undo with: aurora-dispatch uninstall
aurora-dispatch doctor       # what is registered, what is missing and how to fix it
```

Then log in to your model providers with `opencode auth login` and ask your agent to connect your models (see below).

## Build

Requirements: Go 1.26 or newer (see `go.mod`), and `golangci-lint` for development.

```sh
go build ./...
go vet ./...
golangci-lint run
go test -race ./...
```

The server binary is `cmd/aurora-dispatch`. Integration tests (they use fakes by default and never need credentials) run with a build tag:

```sh
go test -tags integration ./...
```

Tests that call the real model are additionally gated behind `AURORA_E2E=1` and need the opencode CLI logged in:

```sh
AURORA_E2E=1 go test -tags integration ./internal/adapters/mcp/ -run TestRealTaskEndToEnd
```

## Run

Serve MCP over stdio (this is what AI agents connect to):

```sh
aurora-dispatch -config aurora-dispatch.json
```

Without `-config`, the server loads `~/.aurora-dispatch/config.json` if it exists and falls back to built-in defaults otherwise. **No model is configured out of the box**: connect your models first with the `models` subcommands (see below), then point your agent at the server.

### Knowing what it costs

Providers bill differently: pay per token, a monthly credit plan, or a flat subscription. Tell your agent how each is billed ("my MiMo plan is 4.1 billion credits a month, renewing on the 20th, rates are in its docs") and it records it with `set_plan`. Afterwards `get_usage` explains usage per provider in its own terms, for example "about 33% of the monthly credits", instead of a misleading 0 dollars. A credit plan can also carry a hard cap ("never use more than 70% of it"), after which its models are no longer used. The figures are estimates from the tokens Aurora ran; the provider's console is the source of truth.

### Connecting models

**Through your agent (recommended).** Log in to your providers once with `opencode auth login`, then ask your agent in plain words, for example "connect the free models first, my Gemini keys from `~/gemini-keys.txt`, and cap my friend's Claude at 35% a week". The agent uses the setup tools (`setup_status`, `discover_models`, `add_model`, `set_credentials`, `set_account_cap`); nothing is built in and no secret goes through the agent.

**From the terminal:**

```sh
aurora-dispatch models available                       # what the harness can reach
aurora-dispatch models add openrouter/z-ai/glm-5.3-flash \
    --min trivial --max critical                     # add a model
aurora-dispatch models add openrouter/z-ai/glm-5.3 \
    --min trivial --max critical --manual            # used only when forced
aurora-dispatch models list                            # the configured catalog
aurora-dispatch models test openrouter/z-ai/glm-5.3-flash   # a trivial real prompt
aurora-dispatch models remove openrouter/z-ai/glm-5.3-flash
```

`add` validates the id against the harness listing and persists it to `~/.aurora-dispatch/config.json` (atomic write; `-config` overrides the default path). Logins stay inside the opencode CLI's own store, which aurora-dispatch never reads.

### Inspecting usage and history

```sh
aurora-dispatch usage --since 2026-12-01T00:00:00Z     # tokens, steps, cost by model and by day
aurora-dispatch history --last 20                      # the finished tasks
```

### Configuration

```json
{
  "store": "sqlite",
  "runner": "opencode",
  "log_level": "info",
  "retention_seconds": 86400,
  "log_max_size_mb": 10,
  "log_max_backups": 3,
  "history_retention_days": 90,
  "models": [
    { "id": "openrouter/z-ai/glm-5.3-flash", "min": "trivial", "max": "critical" }
  ],
  "opencode": { "binary": "opencode", "agent": "aurora" }
}
```

- `models` is the router's catalog in preference order: the first model whose difficulty range covers the estimate wins. `max_concurrent` optionally bounds how many tasks run at once on that model (0 = unlimited); the bound is per model, not shared by the provider's other models, and it counts the tasks of every open session. `manual` (default false) keeps a model out of automatic routing: it runs only the tasks that force it with `model`. A model that failed most of its recent tasks of the same difficulty is used only when no other covers it.
- `runner: "fake"` replaces the harness with a scripted fake; `fake.steps` scripts it (see [examples/](examples/README.md)).
- `opencode.max_steps` (default 150) and `opencode.task_timeout_seconds` (default 14400) cap one worker run so a runaway task cannot burn quota. The timeout also covers workers of `claude` accounts, a task can set its own with `time_limit_seconds`, and a task stopped by it can be resumed. `opencode.stall_timeout_seconds` (default 1200, 0 disables) stops a worker that prints nothing for that long, `claude` accounts included, and another model takes over; a command is only reported when it ends, so keep it above your longest build. Worker tool output is also truncated (400 lines or 20 KB) and the worker is told to read narrowly, because every token in the context is paid again on each step.
- Logins (`opencode auth login`, Claude Code, Codex) stay in each CLI's own store, which aurora-dispatch never opens. API keys you list under `credentials` are read into memory and passed to the worker through its environment; they are never written to the configuration or the logs.
- **Several keys per provider.** `credentials` lists where the keys come from (never the keys themselves); each worker run gets the least recently used key and a rate-limited key rests before it returns:

  ```json
  "credentials": { "google": { "env": "GEMINI_API_KEY", "keys_file": "C:\\Users\\me\\gemini-keys.txt" } },
  "limit_cooldown_minutes": 15,
  "account_limit_cooldown_minutes": 60
  ```

  `account_limit_cooldown_minutes` is how long every model of a provider rests after its subscription account (ChatGPT, Claude) reports its usage limit, because all its models share that quota.

- **Hard usage caps.** `accounts` stops a subscription account at a percentage of its session or weekly window, whoever consumed it. `type` is `claude` (workers run on that Claude Code login through its `config_dir`, so models are `<provider>/<claude-model>`), `codex` (caps the ChatGPT login opencode uses; the usage is measured by running one tiny `codex exec` request at most every 30 minutes, because the Codex session log only changes when the Codex CLI itself runs) or `command` (a program printing `{"session_percent":n,"weekly_percent":n}`). If the usage cannot be read the account is blocked. See [ADR 0015](docs/adr/0015-key-pools-and-usage-caps.md).

  ```json
  "accounts": {
    "claude-friend": { "type": "claude", "probe_model": "<cheapest model>", "config_dir": "C:\\Users\\me\\.claude-friend", "limits": { "session_percent": 50, "weekly_percent": 35 } },
    "openai": { "type": "codex", "limits": { "session_percent": 75, "weekly_percent": 80 } }
  }
  ```

### Local storage

```text
~/.aurora-dispatch/
  config.json   operator configuration
  state/        aurora.db: versioned SQLite store + append-only usage ledger
  logs/         rotating structured log (task lifecycle at info level)
  history/      index.jsonl + YYYY/MM/<task-id>.md task summaries
  runs/         ephemeral run directories, removed when tasks end
  harness/      your opencode.json while a run replaces it
```

The old flat layout (a database directly under `~/.aurora-dispatch`) is migrated into `state/` automatically on the next server start. See [ADR-0010](docs/adr/0010-storage-layout.md).

### Registering with an AI agent

Point the agent's MCP client at the binary over stdio. For example, in an agent's MCP configuration:

```json
{
  "mcpServers": {
    "aurora-dispatch": {
      "command": "/usr/local/bin/aurora-dispatch",
      "args": ["-config", "/etc/aurora-dispatch.json"]
    }
  }
}
```

#### One server for every session

Over stdio each agent session starts its own process. To share one, keep this running:

```sh
aurora-dispatch -http 127.0.0.1:4517
```

and register its address with Claude Code instead of the binary:

```sh
claude mcp remove aurora-dispatch -s user
claude mcp add --transport http -s user aurora-dispatch http://127.0.0.1:4517
```

Do not register it this way with opencode, whose workers would see it ([ADR-0035](docs/adr/0035-one-server-for-every-session.md)).

### Trying it without a model

```sh
aurora-dispatch -config examples/fake-demo/config.json
```

Then, from any MCP client, call `submit_task` with `instructions`, an absolute `workspace` and optional `deliverables`; the scripted fake writes the deliverables and completes (including one simulated limit handoff). [examples/README.md](examples/README.md) walks through the whole flow.

## Documentation

- [Vision](docs/vision.md)
- [Architecture](docs/architecture.md)
- [MCP tools contract](docs/mcp-tools.md)
- [Glossary](docs/glossary.md)
- [Roadmap](docs/roadmap.md)
- [Backlog](docs/backlog.md)
- [Installation guide for AI agents](docs/install-for-agents.md)
- [Instructions for supervisor agents](docs/usage-for-agents.md)
- [Task history format](docs/history-format.md)
- [Decision records](docs/adr/)
- [Contributing](CONTRIBUTING.md)
- [Engineering rules and agent guide](AGENTS.md)
- [Security policy](SECURITY.md)
- [Code of conduct](CODE_OF_CONDUCT.md)

## License

[MIT](LICENSE)
