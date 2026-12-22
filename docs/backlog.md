# Backlog

Planned work that is **not part of the current build**. Do not implement anything here until the maintainer moves it into the roadmap. The only requirement today is that the architecture does not block it.

## Agent integration (installer)

`aurora-dispatch install`, `uninstall` and `doctor` cover Claude Code, Codex, opencode and Cursor ([ADR-0023](adr/0023-agent-installer.md)). What remains:

- **More agents.** GitHub Copilot, Antigravity and others, each in its own adapter package under `internal/adapters/installer/<agent>`.
- **Install scripts.** The one-command scripts register the MCP server with Claude Code only; they could run `aurora-dispatch install` instead.
- **Guided account setup.** After installing, walk the user through connecting the provider accounts they need, with plain-language instructions and a check that each account works.

### Open questions

- Distribution channels beyond GitHub releases and the install scripts (Homebrew, winget, Scoop).
- Code signing and notarization.
