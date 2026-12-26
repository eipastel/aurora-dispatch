# Vision

## The problem

A strong AI agent working on a big job is slow and expensive when it does everything itself. It reads files, writes code, drafts docs and reviews its own work one step at a time, spending its best (and most limited) model on tasks that cheaper models do well.

Delegating is the obvious fix, but today delegation is manual: you pick a model, start a harness, babysit it, and when the model hits its usage limit the work stops half done.

## What aurora-dispatch is

aurora-dispatch is an MCP server that turns a pool of AI models into on-demand workers.

A calling agent (the **supervisor**) sends a task: what to do, where to do it, what must not be touched, and what kind of output it wants. aurora-dispatch estimates how hard the task is, picks a suitable model, runs a worker inside the given workspace, and returns the result: code, documentation, analysis, review, research, or any mix.

The supervisor can start many tasks in parallel and keep working while they run.

## Core ideas

1. **Delegate by intent, not by model.** The caller describes the job. aurora-dispatch chooses the model. The caller may force a model, but never has to.
2. **Never stop half way.** When a model hits its limit, another model takes over from the last checkpoint and finishes the job.
3. **Parallel by default.** There is no cap on workers. Only each provider's own quota limits throughput.
4. **The caller defines the boundaries.** The caller says what must not be touched, for example because another session is working there. aurora-dispatch passes that to the worker as instructions; it does not enforce or revert anything ([ADR-0011](adr/0011-remove-guard-revert.md)).
5. **Leave no trace.** When a task ends, the workspace contains exactly what the task asked for. No logs, caches, sessions, checkpoints or temporary files.
6. **The harness knows how to code, we say how to be a worker.** Workers keep the harness's own prompt. Our rules are added on top: work alone, stay in the workspace, keep a checkpoint, report honestly ([ADR-0030](adr/0030-worker-rules-on-top-of-the-harness-prompt.md)).
7. **Everything is replaceable.** Providers, the harness, storage and the transport are adapters behind interfaces.

## Who it is for

- Developers who run an expert model as supervisor and want cheap, parallel, reliable workers.
- People who use several AI subscriptions or APIs and want them used well without manual juggling.
- Contributors who want to add providers, harnesses or storage backends without touching the core.

## Non-goals

- Not a chat interface or an IDE.
- Not a model host. It connects to models, it does not serve them.
- Not a replacement for the supervisor. It does not plan the overall project.
- Not a security sandbox against hostile code. Off-limits paths are instructions to the worker, not enforcement; run untrusted work in a container or VM.
- Not an opencode fork. It drives the harness from outside.

## Success looks like

A supervisor submits ten tasks, goes on working, and later collects ten finished results. Some models ran out of quota along the way and the work moved to others without anyone noticing. The workspace holds the requested changes and nothing else.
