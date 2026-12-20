# ADR-0007: CLI model management and persisted configuration

Date: 2026-12-19. Status: accepted.

## Context

Models had to be written into a configuration file by hand. The operator
needs a real way to connect models: discover what the harness can reach,
add it, test it — without touching credentials, which stay inside the
opencode CLI's own credential store.

## Decision

Subcommands of the same binary (default invocation without arguments stays
`serve`, so agent registrations keep working):

- `aurora-dispatch models available` — lists the ids the harness can reach by
  running `opencode models` and printing its id lines.
- `aurora-dispatch models add <provider/model> --min <difficulty> --max
  <difficulty> [--max-concurrent N]` — validates the id against the
  available list, rejects duplicates, then saves it.
- `aurora-dispatch models remove <id>` and `aurora-dispatch models list`.
- `aurora-dispatch models test <id>` — sends a trivial prompt through the
  harness in a temporary workspace and reports success, latency, tokens,
  steps and cost.
- `aurora-dispatch usage` and `aurora-dispatch history` read the local ledgers
  (ADR-0009, ADR-0013).

**Configuration persistence.** The operator configuration lives at
`~/.aurora-dispatch/config.json`. When `-config` is not given, that file is
loaded by default (missing file falls back to built-in defaults); an
explicit `-config` path overrides it. Writes are atomic: the writer creates
a temporary file in the same directory and renames it over the target, so a
crash mid-write cannot truncate the configuration.

**Model id validation.** Model ids may contain more than one slash
(vendors such as `openrouter/z-ai/glm-5.3-flash`); validation is an exact
match against the harness listing, not a two-part split.

## Consequences

- The `~/.aurora-dispatch` directory is created on first configuration write
  or first server start.
- The CLI never reads or prints harness credentials.
