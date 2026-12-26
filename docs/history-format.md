# Task history format

aurora-dispatch records every finished task — `completed`, `partial`,
`failed`, `cancelled` or `interrupted` — outside any workspace, under the history directory of the
state directory (default `~/.aurora-dispatch/history/`). The format is stable
and documented here so other tools can read it.

## `history/index.jsonl`

One JSON object per line, appended in completion order. Fields:

| Field | Meaning |
|---|---|
| `task_id` | The task id. |
| `title` | The task label, may be empty. |
| `workspace` | Absolute workspace path. |
| `state` | Final state: `completed`, `partial`, `failed`, `cancelled` or `interrupted`. |
| `created_at` | RFC 3339 UTC, when the task was submitted. |
| `updated_at` | RFC 3339 UTC, when the task reached its final state. |
| `models` | Comma-separated model ids in the order the task used them. |
| `duration_seconds` | Total wall time of the worker attempts. |
| `input_tokens` / `output_tokens` | Summed token totals. |
| `cost_usd` | Summed cost in USD the harness reported (0 when unknown). |
| `changed_files` | Number of files that changed, as in `get_result`. |
| `handoff_count` | How many times the task changed model. |
| `summary` | One sentence, at most 200 characters. |

Example line:

```json
{"task_id":"t_202612190529250001","title":"greet function","workspace":"C:\\work\\demo","state":"completed","created_at":"2026-12-19T05:29:24Z","updated_at":"2026-12-19T05:31:02Z","models":"openrouter/z-ai/glm-5.3-flash","duration_seconds":97.4,"input_tokens":12851,"output_tokens":512,"cost_usd":0.0021,"changed_files":3,"handoff_count":0,"summary":"Initialized the module, added Hello and the tests, go test passes."}
```

## `history/YYYY/MM/<task-id>.md`

One fixed-format markdown summary per task, filed by the month the task
finished:

```markdown
# Task t_202612190529250001

- Title: greet function
- Outcome: completed
- Model: openrouter/z-ai/glm-5.3-flash
- Tokens: 12851 in / 512 out
- Cost: 0.002100 USD
- Files changed: 3
- Handoffs: 0
- Duration: 97.4 s

Initialized the module, added Hello and the tests, go test passes.

C:\work\demo
```

## Retention

`history_retention_days` (default 90) prunes the history at server startup and
once a day while the server runs: markdown files older than the window are
deleted and the index is rewritten without their lines.
