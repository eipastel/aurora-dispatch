# aurora-dispatch: agent guide

This file is the single source of truth for every AI agent and human working in this repository, whatever the tool (Codex, Copilot, Claude Code, OpenCode, Cursor). It follows the open `AGENTS.md` convention. Humans also read `CONTRIBUTING.md`.

## Which guide you need

- **Asked to install, set up, update or remove aurora-dispatch?** Follow [`docs/install-for-agents.md`](docs/install-for-agents.md). The rest of this file does not apply.
- **Asked to delegate work with it?** Follow [`docs/usage-for-agents.md`](docs/usage-for-agents.md).
- **Asked to change this repository?** Keep reading.

## Canonical files

- **`AGENTS.md`** (this file) holds all rules and instructions.
- **`.agents/skills/<name>/SKILL.md`** holds the canonical skills.
- Tool-specific files only point here and never hold rules of their own: `CLAUDE.md` imports this file, and `.claude/skills/<name>/SKILL.md` points to the matching canonical skill.
- `llms.txt` is the entry point for agents that reach the repository from the web. It only links to the guides.
- To add or change a rule or skill, edit the canonical file. For a new skill, also add its Claude pointer. The `PR checks` workflow fails when a pointer is missing.

## What this project is

aurora-dispatch is an open-source MCP server written in Go. A calling agent delegates tasks to it. It estimates difficulty, routes each task to the best available AI model, runs it in a worker (opencode or Claude Code, with our worker rules on top of the harness's own prompt) inside a caller-defined workspace, and returns the result. When a model hits its limit, another model continues the task exactly where it stopped.

Read `docs/architecture.md` before touching the structure.

## Language

- **Everything in the repository is in English**: identifiers, comments, docs, commit messages, error messages, logs, test names, config keys.
- The language used in conversation with the maintainer does not change this.

## Architecture rules

- **Ports and adapters.** The core defines behavior and the interfaces (ports) it needs. Adapters implement them.
- **Dependency direction is one way**: `adapters → core`. `internal/core` never imports `internal/adapters`.
- **Everything replaceable sits behind an interface**: AI providers, the worker harness, storage, the MCP transport, scratch handling. Swapping one must not touch the core.
- **Interfaces are small and defined where they are consumed.** Return concrete types, accept interfaces.
- **One composition root**: `cmd/aurora-dispatch` wires everything. No globals, no `init()` side effects, no hidden singletons. Dependencies are passed in explicitly.
- **Configuration is injected**, never read from the environment deep inside the code.
- No `util`, `common`, `helpers` or `misc` packages. Name packages by what they do.

## Size and structure limits

- One responsibility per file. Files stay under ~300 lines, functions under ~50. Split before exceeding.
- Packages are small and cohesive. A new concept gets its own package, not another file in a crowded one.
- No giant files, no god structs, no catch-all packages.

## Go practices

- `gofmt`, `go vet` and `golangci-lint` must pass. Tests run with `-race`.
- `context.Context` is the first parameter of anything that blocks, does I/O or can be cancelled. Honor cancellation.
- Wrap errors with `%w`. Use sentinel or typed errors for conditions callers branch on. No `panic` in library code. Never ignore an error silently.
- Every goroutine has an owner that waits for it and a way to stop it (`errgroup` or equivalent). No fire-and-forget goroutines.
- Structured logging with `log/slog`. No `fmt.Println` debugging left behind.
- Every exported identifier has a doc comment that starts with its name. Comments explain why, not what.
- Prefer the standard library. Add a dependency only when it clearly pays for itself, and say why in the PR.

## Testing

- Table-driven unit tests next to the code. Test behavior through the public API.
- Use hand-written fakes for ports. No mocking frameworks.
- Slow or external tests live behind a build tag (`integration`) and are never required for a normal `go test ./...`.
- Fix bugs with a failing test first.

## Clean runs (no junk)

- All runtime state (checkpoints, logs, harness sessions) lives outside the workspace, under `~/.aurora-dispatch/runs/<task-id>`, and is removed when the task ends, on every exit path including errors and cancellation.
- The only files written into the workspace are the ones the task asked for. Compare workspace state before and after a task and report or remove anything unexpected.
- The workspace a task works on must end the run exactly as the task requested: no temporary files, logs, caches, harness sessions, checkpoints or any other trace of aurora-dispatch's own execution. This is a hard requirement of the product, not a style preference.

## Safety

- The caller's protected paths are communicated to the worker through its instructions; aurora-dispatch never reverts workspace changes, because other sessions may legitimately change the same workspace in parallel. Reports, notes, logs and files the task does not need are forbidden by the worker instructions; the summary travels only in the result bundle (ADR-0011, ADR-0008, ADR-0030).
- There is no worker-count limit. Concurrency is limited only by each provider's own quota and by the optional queue of each model (`max_concurrent`), which every server process shares (ADR-0022). Several tasks may run in parallel in the same workspace; the caller coordinates them through the instructions (ADR-0012).

## Changes

- Make the smallest change that solves the task. No drive-by refactors, no abstractions or options nobody asked for.
- Update docs and tests in the same change as the code.
- Architecture-level decisions get an ADR in `docs/adr/` (`NNNN-short-title.md`).
- User-visible changes get a line under `## [Unreleased]` in `CHANGELOG.md` in the same PR. Releases follow `docs/releasing.md`.

## Git

- **Never commit, push or open a pull request unless the person you work for explicitly authorizes it, every time.** An earlier authorization does not carry over to later changes. Leave changes uncommitted by default.
- Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`), imperative mood, English.
- No tool-attribution footers in commits or pull requests (`Co-Authored-By`, "Generated with ..."). AI involvement is declared only in the pull request's `## AI Disclosure` section.

## Definition of done

`gofmt` clean, `go vet` clean, `golangci-lint` clean, `go test -race ./...` passing, docs updated, no files over the size limits, no leftover junk.

## Start with the goal

- Confirm the checkout, branch, uncommitted changes and the requested outcome before editing. Preserve existing changes and human authorship.
- Read `CONTRIBUTING.md` and `docs/architecture.md` before proposing a change. Make the smallest change that fixes the actual problem.
- One problem per pull request. Agree on scope with the maintainer in an issue before adding a feature or changing the architecture, and link that decision.
- Delegate only independent work in parallel, with a distinct scope and concrete acceptance checks for each worker. You own integration and the final proof.

## Prove the change

- Run `gofmt`, `go vet ./...`, `golangci-lint run` and `go test -race ./...` and report what you observed, not what you expect. Say what you could not test.
- Tests must pass on Linux, macOS and Windows: never hardcode a platform path in a test.
- Leave nothing behind: no summaries, reports, backups, logs, binaries or scratch files in the repository or the workspace.
- Never put secrets, API keys, personal paths or private data in code, commits, issues or pull requests.

## Opening a pull request

- Follow `.github/PULL_REQUEST_TEMPLATE.md`. Lead with the problem and give reproducible verification.
- Open it with yourself as the assignee: `gh pr create --assignee @me`. A workflow also assigns the author when it forgot.
- End the body with an **AI Disclosure** section naming each model and harness that implemented the change (see `CONTRIBUTING.md`). A pull request without it fails the check.
- Credit and link the original work when you adapt someone else's code.
- Never merge your own pull request, change branch protection, or push to `main`. The default is a human merge.

The `file-pr` skill (`.agents/skills/file-pr/SKILL.md`) walks through opening a pull request step by step.
