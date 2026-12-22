# ADR-0026: Configuration changes reach every open session

Date: 2026-12-22. Status: accepted. Amends [ADR-0016](0016-configuration-through-mcp-tools.md).

## Context

Each agent session runs its own server process, and all of them share one configuration file. A setup tool saved its change to the file and applied it to its own process only. The other sessions kept the configuration of their start, while their own setup tools read the file. A model added in one session was therefore "not configured" for `submit_task` and "already configured" for `add_model` in another, and agents worked around it by removing and adding the model again, which changed its place in the preference order for everybody.

## Decision

- Before every tool call, and in every maintenance pass for the tasks that wait for a model, the server reads the configuration file and applies it when its models, credentials, accounts or plans differ from the ones in use. The file is small, so it is read and compared instead of watched: no dependency, no goroutine and no missed event.
- An unchanged configuration is never applied again, because that would forget which keys rest and the account usage read so far.
- A missing, broken or invalid file keeps the configuration in use and is logged.
- The other settings (store, runner, limits of a run, cooldowns, logging) are still read only at startup.

## Consequences

- Editing the file by hand works without a restart too.
- Tasks already running keep their model. A removed model is not chosen again.
