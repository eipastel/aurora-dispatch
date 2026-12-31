# Security Policy

## Reporting a vulnerability

Do not open a public issue for security problems. Report them privately to
the maintainer by email at thiagodev.diogo@gmail.com with steps to
reproduce, the expected and actual behavior, and your environment. You will
get an acknowledgment within a week and a fix or a mitigation plan within
30 days for confirmed issues.

## Supported versions

Only the latest [release](https://github.com/eipastel/aurora-dispatch/releases/latest) and the `main` branch are supported. Fixes are not backported to older releases.

## Threat model and boundaries

aurora-dispatch runs AI workers on your machine, inside workspaces you
declare. Workers run with your permissions and without permission prompts.
The paths a caller marks as off-limits are only instructions to the worker:
nothing enforces them and nothing is reverted. aurora-dispatch is **not** a
security sandbox against hostile code or a hostile model: run untrusted work
in a container or a virtual machine.

Logins (opencode, Claude Code, Codex) stay in each CLI's own store, which
aurora-dispatch never opens. API keys you configure through `keys_file` or
`keys_env` are different: they are read into memory and passed to the worker
process through its environment, so the worker and the commands it runs can
read them. They are not written to the configuration or the logs, and setup
tools accept only references to them, never a key.

While a task runs, the workspace's `opencode.json` is replaced and the
original, which may itself hold secrets, is copied to the state directory
(owner-only where the system supports it) until it is restored.

A running server replaces its own binary with newer releases of this
repository, after checking the published checksum. Set `"auto_update": false`
to update only by hand (`aurora-dispatch update`).

Runtime state lives under `~/.aurora-dispatch` and is removed when tasks end.
Result bundles (summaries, diffs, documents) are kept in the local store
for the retention period (default 24 hours) and never written into
workspaces.
