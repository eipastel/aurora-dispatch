# Contributing to aurora-dispatch

Thanks for helping. This guide keeps contributions easy to review and the codebase easy to evolve.

## Before you start

1. Read [`docs/architecture.md`](docs/architecture.md) and [`AGENTS.md`](AGENTS.md). The rules in `AGENTS.md` apply to humans and AI assistants alike.
2. For anything bigger than a small fix, open an issue first and describe the problem and your approach.
3. Architecture-level changes need an ADR in `docs/adr/`.

## Development setup

Requirements: Go (version pinned in `go.mod`) and `golangci-lint`.

```sh
go build ./...
go vet ./...
golangci-lint run
go test -race ./...
```

Integration tests need a build tag: `go test -tags integration ./...`.
They use fakes by default and never need credentials. Tests that call the
real model also need `AURORA_E2E=1` and a logged-in opencode CLI; give them
a generous timeout because provider rate limits retry:

```sh
AURORA_E2E=1 go test -tags integration -timeout 30m ./...
```

## Workflow

1. Fork and create a branch: `feat/<topic>`, `fix/<topic>` or `docs/<topic>`.
2. Keep the change small and focused: one concern per pull request.
3. Write or update tests and docs in the same change.
4. Use Conventional Commits (`feat: add provider quota endpoint`).
5. Open a pull request and fill in the template. Explain what changed and why.

## Pull request checklist

- [ ] Everything is in English (code, comments, docs, messages).
- [ ] `gofmt`, `go vet`, `golangci-lint` and `go test -race ./...` pass.
- [ ] No file over ~300 lines or function over ~50 lines.
- [ ] `internal/core` does not import `internal/adapters`.
- [ ] New behavior has tests; new exported identifiers have doc comments.
- [ ] No temporary or runtime files committed.
- [ ] Docs updated (and an ADR added if the architecture changed).

## One problem per pull request

Keep each pull request to one problem and include every part needed to fix it. Split unrelated cleanup. Search open issues and pull requests first. For a new feature or a design change, agree on the scope with the maintainer in an issue and link it. Credit and link the original author when you adapt other work. Give the steps that failed before, what you observed after, and what remains untested.

## Contributing with AI agents

Work from any model is welcome and you own the result. AI agents start from `AGENTS.md`, and the `file-pr` skill in `.agents/skills/` describes how to open a pull request.

- Open the pull request with yourself as the assignee: `gh pr create --assignee @me`. The `PR assignee` workflow assigns the author if it was left out, except on pull requests from forks.
- End every pull request with an `## AI Disclosure` section, drafts included. Name each model and harness that implemented the change, one per line, including code-writing subagents. Review assistance goes on its own line. Use `Unknown model via <harness>` if the harness hides the model, never a guess. For work with no AI assistance write `No AI assistance used.`
- The `PR checks` workflow fails a pull request that has no disclosure. Disclosure is self-reported; maintainers review scope and evidence on their own.
- Never merge your own pull request. The default is a human merge.

## Common extension points

**Add an AI provider.** Implement the provider port from `internal/core` in a new package under `internal/adapters/provider/<name>/`, register it in `cmd/aurora-dispatch`, and add tests with a fake transport. The core must not change.

**Add a worker harness.** Implement the runner port in `internal/adapters/runner/<name>/`. Same rule: only the adapter and the composition root change.

**Add an AI agent to `install`.** Implement the `Installer` port in `internal/adapters/installer/<name>/` and add it to the list in `cmd/aurora-dispatch`.

**Add a storage backend.** Implement the store port in `internal/adapters/store/<name>/`.

## Releases and the changelog

User-visible changes get a line under `## [Unreleased]` in `CHANGELOG.md` in the same pull request. Maintainers cut releases following [docs/releasing.md](docs/releasing.md).

## Reporting bugs and security issues

Open an issue with steps to reproduce, expected and actual behavior, and your environment. Report security problems privately by email to thiagodev.diogo@gmail.com instead of opening a public issue.
