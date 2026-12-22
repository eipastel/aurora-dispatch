# ADR 0015: Key pools, hard usage caps and the Claude Code runner

## Status

Accepted.

## Context

Free quotas are small and per key, subscriptions belong to people who must not be drained (a friend's Claude plan, the maintainer's ChatGPT plan), and the router had no memory of which model had just hit a limit. Three needs followed: use several keys of one provider, stop using an account at a chosen percentage of its window, and let a Claude subscription work as a worker.

## Decision

**Key pool** (`internal/adapters/credentials`). Config lists, per provider, where keys come from (`credentials.<provider>`: `env` is the variable the harness reads, `keys_file` or `keys_env` hold the keys). The runner leases one key per run through its own `Credentials` port and passes it to the worker process environment; runs spread over the keys that rested longest. A rate-limited key rests for `limit_cooldown_minutes` (default 15). If another key of the provider is usable the outcome carries `RetrySameModel` and the engine continues on the same model with the handoff brief; only when every key rests does the provider's models report `limited`, so the router moves on. Keys live in memory only and never reach logs, the config file or the repository. A provider without configured keys behaves as a single ambient key (the harness login), so limit memory works for free models too.

**Hard caps** (`internal/adapters/usagecap`). `accounts.<provider>` declares `limits.session_percent` and `limits.weekly_percent` and how the account's real usage is read: `claude` (one tiny request reports the account windows; about 900 cached tokens), `codex` (the newest rate limit snapshot in the Codex CLI session logs; a window past its reset reads as empty) or `command` (any program printing `{"session_percent":n,"weekly_percent":n}`). Readings are cached for ten minutes. When the usage cannot be read the provider is blocked: a cap that cannot be checked is not risked. A running Claude worker also reports the windows in its event stream, and the run is stopped the moment a cap is reached, handing the task to another model. A capped account lists its models as `capped`: unlike `limited`, a forced model is never run on it, and a forced request that forbids switching is rejected up front. Providers without an entry have no cap.

**Claude Code runner** (`internal/adapters/runner/claudecode`). Accounts of type `claude` run workers with `claude -p --output-format stream-json`, one `CLAUDE_CONFIG_DIR` per provider, no session persistence, the shared worker instructions (`core.WorkerInstructions`) and no settings, MCP or skills from the workspace. The login stays in the CLI's directory; aurora-dispatch never opens it. Process-tree stopping moved to `runner/proc`, shared with the opencode runner.

**Listings do not wait.** A reading can take up to 90 seconds, so `list_models` and `setup_status` show the last known state and start a background read (`Guard.Peek`, through the provider port's `LastKnownModels`); a capped account never read is `checking`. Routing still waits for a real reading (`Guard.Allowed`), and the server cancels the background reads when it stops.

## Consequences

- Order in `models` is the preference order: put free models first, then capped subscriptions, then paid plans.
- The Codex reading only changes when the Codex CLI runs, so ChatGPT usage made through other tools is seen late; use a `command` source for an exact reading.
- Cooldowns and caps are per server process. Each Claude session starts its own server, so a cooldown learned in one is learned again in another.
- Checkpoint paths are given to workers with forward slashes: a Windows path with backslashes copied into a worker's shell command lost them and created a stray file in the workspace.
