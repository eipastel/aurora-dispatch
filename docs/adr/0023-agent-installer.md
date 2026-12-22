# ADR-0023: Registering the server with AI agents

Date: 2026-12-21. Status: accepted.

## Context

Each AI agent keeps its MCP servers in its own file and format. Users should
not have to edit them, and aurora-dispatch must not damage settings that are
not its own.

## Decision

- `aurora-dispatch install | uninstall | doctor` work through the
  `core.Installer` port, one adapter per agent in
  `internal/adapters/installer/<agent>`: Claude Code, Codex, opencode and
  Cursor.
- An agent's own command line is used wherever it exists, so its format stays
  its own. A file is edited directly only where there is no command (Cursor,
  and removing from opencode).
- Direct edits (`internal/adapters/installer/jsonedit`) keep every other key,
  their order and their value bytes, back up the previous content to
  `<file>.aurora-backup` and write atomically. A file that is not strict JSON
  is left unchanged and the error says what to do by hand.
- No text is added to the agents' global instruction files: the server already
  sends its instructions over MCP on connection. This drops the marked-block
  requirement the backlog had.
- `install` and `uninstall` show what they will change and ask for consent,
  unless `--yes` is given.
- Workers must not see the server, even though it is registered globally: it
  refuses to start inside a worker, detected by the `AURORA_TASK_ID`
  variable.

## Consequences

- A change in an agent's command line or file format needs a change in its
  adapter only.
- The registered command is the path of the running binary, so moving the
  binary requires running `install` again; `doctor` reports the mismatch.
