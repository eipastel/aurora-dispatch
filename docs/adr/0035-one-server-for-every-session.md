# ADR-0035: One server for every session

Date: 2027-01-02. Status: accepted, changed by [ADR-0036](0036-immediate-updates.md): the shared server updates itself.

## Context

Over stdio every agent session starts its own server. With 20 open sessions that was 20 processes, about 1.2 GB of memory and the same maintenance pass repeated 20 times every 30 seconds.

## Decision

- `aurora-dispatch -http 127.0.0.1:4517` serves every session from one process, over the streamable HTTP transport of the SDK. Stdio stays the default.
- Each session gets its own MCP server object over the same engine, so `wait_tasks` without ids still waits only for the tasks of that session.
- Only loopback addresses are accepted, and requests a web page makes from another origin are refused. There is no token: a local process that reaches the port could start the binary itself.
- The user starts and keeps the process running; there is no service installer.

## Consequences

- Closing a session no longer interrupts its tasks. Stopping the shared server interrupts the tasks of every session, and an update needs that restart.
- A worker cannot be recognised by its environment here ([ADR-0023](0023-agent-installer.md)), so a worker that sees the registration could delegate. Workers on Claude accounts ignore registered servers, so Claude Code can use the shared server. opencode workers read opencode's configuration, so opencode itself must stay on stdio.
- `install` and `doctor` know only the stdio registration: running `install` puts it back.
