# Backlog

Planned work that is **not part of the current build**. Do not implement anything here until the maintainer moves it into the roadmap. The only requirement today is that the architecture does not block it.

## Release and one-click install

Goal: a non-technical user downloads a GitHub release, runs it, and every AI agent on their machine can use aurora-dispatch, with no manual configuration.

### Release pipeline

- Cut a release from GitHub (tag or release button) and have CI build and publish signed binaries for Windows, macOS and Linux (for example with GoReleaser).
- Ship a simple installer per platform and a checksums file.
- Changelog generated from Conventional Commits.

### Agent integration (installer)

On install, aurora-dispatch registers itself with the agents found on the machine. For each supported agent it does two things:

1. Registers the MCP server in that agent's global configuration.
2. Adds usage instructions to that agent's global instruction file, so the agent knows when and how to delegate to aurora-dispatch.

Initial target agents: Claude Code, opencode, Codex, GitHub Copilot, Cursor, Antigravity. More can be added.

### Requirements

- **Strictly separate module.** Integration code lives in its own adapter package per agent (for example `internal/adapters/installer/<agent>`) behind an installer port in the core. The core knows nothing about specific agents.
- **Release-only.** The server never edits agent configuration during development or normal operation. Only the explicit install step does.
- **Easy to switch.** Each agent integration can be enabled and disabled independently. Commands: `install`, `uninstall`, `doctor` (reports what is configured and what is missing).
- **Safe by design.** Idempotent. Edits only inside clearly marked blocks (begin and end markers) so they can be updated or removed cleanly. Backs up any file before changing it. Shows what it will change and asks for consent.
- **Guided account setup.** After installing, walk the user through connecting the provider accounts they need, with plain-language instructions and a check that each account works.
- **Reversible.** `uninstall` removes every block and registration it added and leaves everything else untouched.

### Open questions

- Distribution channels beyond GitHub releases (Homebrew, winget, Scoop).
- Code signing and notarization.
- How each agent exposes its global instruction file and MCP registration, to be researched per agent when this work starts.
