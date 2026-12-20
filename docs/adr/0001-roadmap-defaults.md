# ADR-0001: Adopt the roadmap defaults

Date: 2026-12-19. Status: accepted. The isolation bullet was partially
superseded by [ADR-0011](0011-remove-guard-revert.md) (no snapshot/revert,
protection is instructions-only).

## Context

`docs/roadmap.md` lists defaults the implementer should adopt unless the
maintainer says otherwise, and asks that each adoption be recorded here. The
maintainer has not overridden any of them.

## Decision

1. **Storage: SQLite with a pure-Go driver.** The store port has two
   adapters: `internal/adapters/store/sqlite` (default, driver
   `modernc.org/sqlite`, no CGO) and `internal/adapters/store/memory` (tests
   and the `-store memory` mode).
2. **Isolation: workers act directly on the workspace.** Protection comes
   from `core/guard` plus a before/after workspace comparison; violations are
   reverted and reported. A git-worktree mode can be added later as another
   adapter behind the same runner port.
3. **MCP transport: stdio first**, using the official Go SDK
   `github.com/modelcontextprotocol/go-sdk` for protocol correctness
   (handshake, schemas, content types) instead of a hand-rolled JSON-RPC
   loop. The transport is injected, so other transports can be added without
   touching the tools.
4. **Language and tooling: Go 1.26, `golangci-lint`, GitHub Actions CI**
   (`.github/workflows/ci.yml`).

## Consequences

- The SDK is the only protocol dependency; it was chosen because MCP
  correctness (initialize handshake, input/output schemas, error results) is
  exactly what a hand-rolled loop gets subtly wrong against real clients.
- The engine snapshot workspaces in memory (hash + content, capped per
  file). Workspaces far larger than that are compared by hash only, without
  content diffs.
