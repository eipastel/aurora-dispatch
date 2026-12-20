# Roadmap

Milestones build on each other. Each one has an exit gate: it is done only when its gate passes, verified by running it. Follow `AGENTS.md` throughout. Read `vision.md`, `architecture.md`, `glossary.md` and `mcp-tools.md` first.

## Defaults for the implementer

Use these unless the maintainer says otherwise, and record each in an ADR in `docs/adr/`:

- **Storage:** SQLite with a pure-Go driver (no CGO), behind the store port.
- **Isolation:** workers act directly on the workspace, protected by the guard and verified by a before/after comparison. A git-worktree mode can be added later as another adapter.
- **MCP transport:** stdio first.
- **Language and tooling:** Go, `golangci-lint`, GitHub Actions CI.

Research tasks (for example how to run opencode without its default instructions) must be investigated against the real tool, not assumed. Write findings in an ADR.

## M0 — Skeleton

`go.mod`, folder layout from `architecture.md`, lint config, CI, and a runnable MCP server exposing `list_models` backed by a fake provider.

Gate: `go build`, `go vet`, lint and `go test -race ./...` pass; an MCP client can call `list_models` over stdio.

## M1 — Core task flow with fakes

Task lifecycle, in-memory and SQLite stores, a fake provider and a fake runner. Tools: `submit_task`, `get_task`, `list_tasks`, `wait_tasks`, `get_result`, `cancel_task`.

Gate: an end-to-end test submits tasks through the real MCP transport, waits for them and reads results, with fakes standing in for AI.

## M2 — Guard and clean runs

Run directories under `~/.aurora-dispatch/runs`, protected paths enforced, workspace compared before and after each task.

Gate: tests prove that (a) a worker trying to modify a protected path is blocked or reverted and reported in `violations`, and (b) after completed, failed and cancelled tasks the workspace holds only the requested output and the run directory is gone.

> Superseded in part by [ADR-0011](adr/0011-remove-guard-revert.md): protection is instructions-only, no revert, no `violations` field; the run-directory half of the gate still holds.

## M3 — Real runner and first real provider

opencode adapter with aurora-dispatch's own instructions, and one real provider (an OpenAI-compatible endpoint is the simplest).

Gate: a real task (for example "write a small function with tests") runs end to end through MCP and produces a correct, tested result in a temporary workspace.

## M4 — Routing

Difficulty estimation, model selection, `list_models` with real quota data, forced models.

Gate: tests show easy tasks go to cheaper models, hard ones to stronger models, and a forced model is never overridden.

## M5 — Checkpoints and handoff

Checkpoints written while the worker runs, limit detection, `paused_by_limit`, handoff brief, `resume_task`.

Gate: an end-to-end test with a provider that runs out of quota mid-task shows the task finishing on another model, continuing from the checkpoint without redoing finished work; a forced model without switching waits and then resumes.

## M6 — Parallelism and hardening

Many simultaneous tasks, per-provider queues, cancellation under load, race tests, failure injection.

Gate: 50 parallel tasks complete with no data races, no leftover run directories and no stray files in any workspace.

## M7 — Open-source readiness

README with build and usage instructions, examples, `SECURITY.md`, `CODE_OF_CONDUCT.md`, issue and PR templates.

Gate: a new contributor can clone, build, run the examples and add a provider by following only the docs.

## Out of scope for this build

Release pipeline, installers and automatic agent integration are tracked in [`backlog.md`](backlog.md). Do not implement them. Do keep the architecture ready for them (an installer port in the core with no agent-specific code).

## Final end-to-end acceptance

Run, and show the output of, all of the following before calling the project working:

1. `gofmt`, `go vet`, `golangci-lint` clean; `go test -race ./...` and `go test -tags integration ./...` pass.
2. Start the server over stdio and drive every tool in `mcp-tools.md` with a real MCP client.
3. Submit several parallel tasks on separate temporary workspaces with a real model and verify the results.
4. Force a limit mid-task and verify the handoff finishes the job.
5. Verify protected paths held and every workspace ended with only the requested output.
