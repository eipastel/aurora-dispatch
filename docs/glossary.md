# Glossary

Use these terms exactly. Code, docs and tool names must follow them.

| Term | Meaning |
|---|---|
| **Supervisor** | The calling agent (or person) that submits tasks through MCP. Usually a strong expert model. |
| **Task** | One unit of delegated work, with an id, a lifecycle and a result. |
| **Worker** | A running execution of a task: a harness process driven by one model. A task can have several workers over its life, one after another. |
| **Workspace** | The absolute directory a task works in. Provided by the supervisor. Must end a run containing only the requested output. |
| **Instructions** | The supervisor's description of what the task must do. |
| **Output kind** | What the task must produce: `code`, `docs`, `explanation`, `analysis`, `review`, `research`, or several. |
| **Difficulty** | How demanding a task is: `trivial`, `easy`, `medium`, `hard`, `critical`. The supervisor gives a hint, the router estimates its own value. |
| **Provider** | A connection to one AI service (API, subscription or CLI). Offers one or more models. |
| **Model** | A specific AI model offered by a provider, identified as `<provider>/<model>`. |
| **Quota** | What a provider says a model can still consume before its limit, and when it resets. |
| **Router** | The component that estimates difficulty and chooses the model for a task. |
| **Forced model** | A model the supervisor explicitly requires. The router never overrides it. |
| **Runner** | The adapter that starts and controls a worker (opencode first). |
| **Harness** | The agent program a runner drives (opencode). Keeps its own prompt; aurora-dispatch's worker rules are added to it. |
| **Worker rules** | What every worker is told besides the harness's prompt (`core.WorkerInstructions`). |
| **Role** | The specialist that does a task: `coder`, `reviewer`, `tester` or `writer`. |
| **Project guide** | The instruction files, documents and skills of a project, listed in the worker's prompt. |
| **Testing level** | How much a worker checks its own work: `none`, `build`, `focused` or `full`. |
| **Partial** | A task whose worker delivered useful work and named what is missing. Can be resumed. |
| **Checkpoint** | A saved snapshot of task progress: plan, finished steps, files touched, what remains. Written while the worker runs. |
| **Handoff** | Moving a task from one model to another after a limit is hit, using a brief built from the latest checkpoint. |
| **Handoff brief** | The text given to the new worker so it continues exactly where the previous one stopped. |
| **Guard** | Removed: protected paths are instructions only and the workspace is never reverted (ADR-0011). |
| **Protected path** | A path (or glob) in the workspace that a worker must not modify. Declared by the supervisor and communicated to the worker through its instructions. |
| **Run directory** | Runtime-only files for one task, at `~/.aurora-dispatch/runs/<task-id>`. Deleted when the task ends. |
| **Scratch** | The component that owns run directories and cleans up after tasks. |
| **Result bundle** | The final output of a task: summary, changed files, diff, documents, usage and handoff history. |
| **Store** | Persistent storage of task state, checkpoints and result bundles. |
| **Adapter** | Code that implements a port (provider, runner, store, MCP transport, scratch). |
| **Port** | An interface defined by the core that adapters implement. |
| **Core** | Domain types, ports and use cases. Imports no adapter. |
