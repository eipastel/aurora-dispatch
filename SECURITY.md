# Security Policy

## Reporting a vulnerability

Do not open a public issue for security problems. Report them privately to
the maintainer by email at thiagodev.diogo@gmail.com with steps to
reproduce, the expected and actual behavior, and your environment. You will
get an acknowledgment within a week and a fix or a mitigation plan within
30 days for confirmed issues.

## Supported versions

Only the latest `main` branch is supported. There are no release lines yet.

## Threat model and boundaries

aurora-dispatch runs AI workers on your machine, inside workspaces you
declare. Its guard protects workspaces against *accidents* — parallel
sessions colliding, workers touching paths the caller marked as
off-limits. It is **not** a security sandbox against hostile code or a
hostile model: run untrusted work in a container or a virtual machine.

Model credentials are never read, stored or logged by aurora-dispatch; the
harness (opencode) keeps its own credentials in its own store. Secrets
never appear in tool inputs, outputs or logs; `internal` error messages are
scrubbed of anything but the failure itself.

Runtime state lives under `~/.aurora-dispatch` and is removed when tasks end.
Result bundles (summaries, diffs, documents) are kept in the local store
for the retention period (default 24 hours) and never written into
workspaces.
