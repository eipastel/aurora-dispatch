# Examples

Each folder holds a ready-to-run server configuration. All commands assume
you built the binary first:

```sh
go build -o aurora-dispatch ./cmd/aurora-dispatch
```

## fake-demo — the whole flow without a model

`fake-demo/config.json` runs the server with a scripted fake worker: the
first attempt hits a simulated quota limit and hands the task to a second
model, which finishes it. It shows the task lifecycle, the handoff record
and the clean workspace rule without spending any tokens.

```sh
aurora-dispatch -config examples/fake-demo/config.json
```

With the server running, drive it from any MCP client (Claude Code,
opencode, an SDK script). The interesting calls:

1. `list_models` — shows `cheap/a` (trivial–easy) and `strong/b`
   (medium–critical).
2. `submit_task` with:
   ```json
   {
     "instructions": "write the report in two halves",
     "workspace": "/absolute/path/of/an/existing/dir",
     "deliverables": ["report.md"],
     "difficulty_hint": "easy"
   }
   ```
   The reply carries `task_id`, `state`, `estimated_difficulty` and the
   chosen `model` (`cheap/a` for an easy task).
3. `wait_tasks` with `task_ids: ["<task_id>"]` — blocks until the task
   reaches a final state. This demo completes through one handoff.
4. `get_result` with `task_id` — returns the summary, the changed files,
   the documents' sizes and a `handoffs` entry `cheap/a -> strong/b`. Add
   `include: ["diff", "documents"]` to get the contents.

## real — the opencode runner

`real/config.json` runs real workers through the opencode CLI with
`openrouter/z-ai/glm-5.3-flash`. Log the CLI in first (`opencode auth
login`); aurora-dispatch never touches credentials. To pick another model:

```sh
aurora-dispatch models available
aurora-dispatch models add <provider/model> --min trivial --max critical
aurora-dispatch models test <provider/model>
```

```sh
aurora-dispatch -config examples/real/config.json
```

Submit a task the same way as above. The worker runs inside the workspace
with aurora-dispatch's rules on top of opencode's own prompt, writes its
checkpoints outside the workspace, and leaves in it only what the task needs.

## Registering with your agent

Add the server to the agent's MCP configuration as shown in the top-level
[README](../README.md#registering-with-an-ai-agent): command
`<path>/aurora-dispatch`, args `["-config", "<path>/config.json"]`.
