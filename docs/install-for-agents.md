# Installing aurora-dispatch: instructions for AI agents

Follow this page when a user asks you to install, set up, update or remove aurora-dispatch. To change its code instead, read [`AGENTS.md`](../AGENTS.md).

**What it is:** a local MCP server (stdio, one binary) that runs tasks you delegate on other AI models. It needs [opencode](https://opencode.ai) as the worker harness and at least one model the user has access to.

**Ask the user before** you run an installer, change an agent's configuration, or pick models that cost money. Never ask for, read or print an API key or a login: the user logs in on their own.

## 1. Check

```sh
aurora-dispatch version
aurora-dispatch doctor
```

If the command does not exist, go to step 2. `doctor` changes nothing. Each problem it reports names the command that fixes it, so you can run it again after every step until it reports none.

## 2. Install or update the binary

Windows (PowerShell):

```powershell
irm https://thyagopastel.com/mcp/aurora-dispatch/install.ps1 | iex
```

macOS and Linux:

```sh
curl -fsSL https://thyagopastel.com/mcp/aurora-dispatch/install.sh | sh
```

The script verifies the checksum and registers the server with Claude Code when it is installed. It also installs opencode when it is missing, so tell the user before you run it. The binary goes to `%LOCALAPPDATA%\aurora-dispatch\bin` or `~/.local/bin`; call it by its full path if your shell does not find it yet. Settings in `~/.aurora-dispatch` are kept on update.

An installed copy updates itself when it starts and while it runs. To update at once, run `aurora-dispatch update` (version 0.1.10 or later) and ask the user to open new sessions. `"auto_update": false` in the configuration turns the automatic updates off.

## 3. Register it with the user's agents

```sh
aurora-dispatch install --yes             # every supported agent found on the machine
aurora-dispatch install codex --yes       # only one
```

Supported: `claude-code`, `codex`, `opencode`, `cursor`. `--yes` skips the confirmation prompt, so tell the user what will change first. For any other MCP client, add a stdio server that runs the binary with no arguments.

## 4. Connect models

1. The installer of step 2 installs `opencode`. If it is still missing in a new terminal, ask the user to install it from <https://opencode.ai>. The npm package is `@opencode/cli`; `opencode-ai` is the old 1.x and does not work.
2. Ask the user to run `opencode auth login` for each provider they want. It is interactive; you cannot do it for them.
3. List what is reachable and add what the user chose, preferred first (usually free models first, paid last):

```sh
aurora-dispatch models available
aurora-dispatch models add <provider/model> --min trivial --max critical
```

`--min` and `--max` are the easiest and hardest tasks the model should get: `trivial`, `easy`, `medium`, `hard` or `critical`.

## 5. Verify

```sh
aurora-dispatch doctor
aurora-dispatch models test <provider/model>    # sends one tiny real prompt
```

Then ask the user to **open a new session** of their agent, because agents load MCP servers at startup. In that session the tools `submit_task`, `wait_tasks` and `get_result` are available, and `setup_status` shows the configuration.

## Using it

The server sends its usage rules when an agent connects. The short version: `submit_task` with clear instructions, an absolute `workspace` and a `difficulty_hint`; keep the `task_id`; call `wait_tasks` until nothing is pending; read each `get_result` and verify it. More in [usage-for-agents.md](usage-for-agents.md) and the [tool contract](mcp-tools.md).

## Problems

| Symptom | Do |
|---|---|
| The tools do not appear | Open a new session, then run `aurora-dispatch doctor`. |
| `no_models_configured` | Step 4. |
| A task fails at once | Read its `error` with `get_task`, then `aurora-dispatch models test <id>`. |
| Tasks wait and never start | `list_models`: the model may be `limited`, `capped`, or busy up to its `max_concurrent`. |
| Anything else | The log is `~/.aurora-dispatch/logs/aurora.log`. |

## Removing it

`aurora-dispatch uninstall --yes` removes the registrations. The binary and `~/.aurora-dispatch` (settings, history) stay; delete them only if the user asks.
