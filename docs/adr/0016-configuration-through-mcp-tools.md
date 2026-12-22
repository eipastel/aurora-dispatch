# ADR 0016: Configuration through MCP tools

## Status

Accepted.

## Context

Models, key pools and usage caps live in the config file and nothing about them is built into the code (ADR 0006). Editing JSON by hand, or running terminal commands, is a poor experience for a product whose user already talks to an agent.

## Decision

The server exposes setup tools (`setup_status`, `discover_models`, `add_model`, `remove_model`, `set_credentials`, `remove_credentials`, `set_account_cap`, `remove_account_cap`) backed by `internal/setup`. Each change loads the config from disk (another session may have changed it), applies the change, validates the whole file, saves it atomically and applies it to the running server: the engine's model list, the provider statuses, the key pool, the usage guard and the Claude accounts all take changes without a restart.

Safety rules of the tools:

- No secret is ever an input. Keys are referenced by `keys_file` (absolute, inside the user's home, small, one key without spaces per line) or by variable names. A key is sent to a provider as a credential, so a tool must not be able to point the pool at an arbitrary private file.
- The `command` account type runs a program and is therefore not available through a tool; it can only be set in the config file.
- Logins stay with the harness (`opencode auth login`); only the user can do them.
- Tool results never contain keys; `setup_status` reports counts.

## Consequences

- An agent can set the whole thing up by conversation, and the repository ships no model, key or account.
- Other open sessions (each has its own server process) see a change at their next tool call ([ADR-0026](0026-live-configuration.md); before it, after they restarted); the config file is the shared truth and every change re-reads it first.
