# MCP tools contract

This is the public contract of aurora-dispatch. Changing it is a breaking change and needs an ADR.

Conventions: names are `snake_case`, all paths are absolute, all timestamps are RFC 3339 UTC, durations are in seconds.

## Task lifecycle

```
queued -> running -> completed
                 \-> partial -> queued (resume_task)
                 \-> failed
                 \-> cancelled
                 \-> interrupted -> queued (resume_task)
running -> paused_by_limit -> running
queued, paused_by_limit -> failed, cancelled, interrupted
```

- `paused_by_limit`: the current model hit its limit. If the model was not forced, or `allow_model_switch` is true, the router picks another model and the task goes back to `running` through a handoff. Otherwise it waits here until the quota resets or the supervisor calls `resume_task`. A model that hit its limit is tried again by the same task when its cooldown ends (5 minutes when none is configured) or when its provider reports quota again.
- `interrupted`: the server process that ran the task stopped, usually because its agent session was closed, the worker reached its time limit ([ADR-0027](adr/0027-time-limit-interrupts.md)), or it stalled with no model left to take over ([ADR-0029](adr/0029-stalled-workers.md)); `error` says which. Nobody works on the task, and `resume_task` continues it from its last checkpoint, in any session ([ADR-0024](adr/0024-resume-interrupted-tasks.md)). When the process was killed, another server marks the task about two minutes later.
- `partial`: the worker delivered useful work and named what is missing, in `missing` ([ADR-0031](adr/0031-partial-tasks.md)). It is not a failure: accept the work, finish it, or call `resume_task`, which continues from the last checkpoint with what is missing.
- `completed`, `failed` and `cancelled` are final. `wait_tasks` and `get_result` treat `interrupted` and `partial` as finished too: the result holds what is known of the work so far.

A run that fails because of the provider or the connection (a 5xx answer, a dropped connection, a blocked response) does not fail the task at once ([ADR-0028](adr/0028-retry-provider-failures.md)). The same model runs again after 10 seconds; a second such failure in a row hands the task off to another model, when the routing rules allow one, and `handoffs` records the error. The task fails after 4 such attempts, or as soon as no model can take it (a forced model that may not switch: after its second failure), with the provider's message and the number of attempts in `error`.

A worker that prints nothing for `opencode.stall_timeout_seconds` (default 1200, 0 disables) is stopped ([ADR-0029](adr/0029-stalled-workers.md)). Its model is not tried again for this task, and another takes over at once, with the stall in `handoffs`. When no model can take it, or at 4 failed attempts (stalls and provider failures together), the task becomes `interrupted`; `resume_task` continues it, also on another `model`.

## Tools

### `submit_task`

Creates a task and returns immediately. With no models configured the tool fails with `no_models_configured`; configure a model with `aurora-dispatch models add` first.

| Input | Type | Required | Notes |
|---|---|---|---|
| `instructions` | string | yes | What to do. |
| `workspace` | string | yes | Absolute path of an existing directory. |
| `output` | string[] | no | Any of `code`, `docs`, `explanation`, `analysis`, `review`, `research`. Default: let the task decide. |
| `role` | string | no | The specialist that does the task: `coder`, `reviewer` (changes nothing but declared deliverables), `tester` or `writer` ([ADR-0033](adr/0033-native-specialists.md)). Default: from `output` (`code`, then `docs`, then `review`), otherwise none. It does not choose the model. |
| `testing` | string | no | How much the worker checks its work, after everything is written: `none`, `build` (only that it compiles), `focused` (default: the checks the task names, or the quickest that cover the change) or `full`. It wins over the project's instructions, and a check it leaves out does not make the task `partial`. A `tester` with `none` is refused with `invalid_argument`. |
| `difficulty_hint` | string | no | `trivial`, `easy`, `medium`, `hard`, `critical`. Always set it: it is used as the estimated difficulty, which decides the model. Without it the server guesses from the text, `medium` at least, and `next_step` says so. |
| `model` | string | no | Forced model, `<provider>/<model>`. The only way to run a `manual` model; force one only when the user asked for it. |
| `allow_model_switch` | bool | no | Allow a handoff when the model hits its limit. Default `true` unless `model` is set, then `false`. |
| `protected_paths` | string[] | no | Globs relative to the workspace the worker must not touch. They are communicated to the worker through its instructions only; other sessions may work in the same workspace and aurora-dispatch never reverts anything (see [ADR-0011](adr/0011-remove-guard-revert.md)). |
| `deliverables` | string[] | no | Paths relative to the workspace that must be written exactly there. The worker creates the other files the task needs without being told. Never for a summary or report of what was done: the worker is forbidden to create those, and `get_result` already returns the summary, the changed files and, on request, a diff. |
| `title` | string | no | Short label for listings. |
| `time_limit_seconds` | integer | no | How long one worker run may take, up to 86400. Default: `opencode.task_timeout_seconds`, 14400. The worker is told the limit. A run stopped by it leaves the task `interrupted`; a handoff and a resume start a new run with the same limit. |

Returns: `task_id`, `state`, `estimated_difficulty`, `model` (chosen or forced) and `next_step` (a hint to call `wait_tasks` instead of ending the turn). `update_notice` appears when another version was installed after this session's server started: the agent passes it on, because only a new session uses the new version.

### `get_task`

Input: `task_id`. Returns: `state`, `title`, `estimated_difficulty`, `difficulty_hint`, `model`, `handoffs` (count), `progress` (short text from the latest checkpoint), `usage` (per attempt, same shape as `get_result.usage`), `created_at`, `updated_at`, `role`, `testing`, `error` if failed or interrupted, and `missing` if partial.

### `list_tasks`

Input: optional `state` filter and `limit` (default 20, maximum 200). Returns `tasks`, the newest first and of every session, with the same summary fields as `get_task`, and `total`, how many match the filter.

### `wait_tasks`

Blocks until the condition is met or the timeout passes.

| Input | Type | Notes |
|---|---|---|
| `task_ids` | string[] | Tasks to wait for. Pass the ids from `submit_task`. Optional: omitting them waits only for tasks submitted through this same server connection (one connection per agent session), never for other sessions' tasks; the list is lost when the session restarts. |
| `mode` | string | `any` or `all`. Default `all`. |
| `timeout` | number | Seconds. Default 60, maximum 600. |

Returns: the state of every listed task, `timed_out` (bool), `pending` (number of tasks not yet final) and, while tasks are pending, a `next_step` hint telling the agent to call it again. When nothing is pending, `next_step` says what to do with `partial` and `interrupted` tasks. `update_notice` as in `submit_task`. It never fails because of the timeout. The supervisor calls it again.

### `get_result`

Input: `task_id` and optional `include`, a list with `diff`, `documents` or both. Only valid for final states, otherwise error `task_not_finished`.

The contents of the diff and the documents are returned only when `include` names them, because the files are in the workspace and everything returned costs the caller context ([ADR-0025](adr/0025-result-contents-on-request.md)). Each is cut at 50,000 bytes.

Returns the result bundle:

- `summary`: what was done and what to know.
- `files_changed`: list of `{path, change, source}` where `change` is `added`, `modified` or `deleted`. Without `source`, the worker's own tool events reported it. `source: "git"` means that the harness reported nothing but git shows the file changed while the task ran, committed or not: the worker did it through a shell command, or another session did in the same workspace ([ADR-0032](adr/0032-changes-from-git.md)). **Best effort**: files git ignores, and workspaces outside git, only have the tool events.
- `diff_bytes`: the size of the per-file diffs the harness exposed, best effort. 0 when the harness did not expose any; changes with `source: "git"` are never in it, so run `git diff` in the workspace for those.
- `diff`: those diffs, only with `include: ["diff"]`.
- `documents`: list of `{path, bytes}` for the files whose content the harness exposed, plus `content` with `include: ["documents"]`.
- `truncated`: `true` when a requested content was cut.
- `usage`: per attempt, the model's provider and id, `input_tokens`, `output_tokens`, `reasoning_tokens`, `cache_read_tokens`, `cache_write_tokens`, `steps`, `cost_usd` (when the harness reports it) and `duration_seconds`.
- `handoffs`: list of `{from_model, to_model, reason, at}`.

Result bundles are kept in the store (never in the workspace) for a retention period, default 24 hours, configurable.

### `cancel_task`

Input: `task_id`, of any session's task. When another server process runs it, that process is asked to stop it; if it does not within 15 seconds the task is returned as it is, with a `next_step`, and is closed automatically if that process is gone ([ADR-0022](adr/0022-shared-model-limits-and-remote-cancel.md)). Stops the worker and removes the run directory. The workspace is left as the worker left it: aurora-dispatch never reverts workspace changes, because other sessions may legitimately be changing the same workspace in parallel (see [ADR-0011](adr/0011-remove-guard-revert.md)). Returns the final state.

### `resume_task`

Input: `task_id`, optional `model`, optional `allow_model_switch`. Valid in `paused_by_limit`, `interrupted` and `partial`. Continues the task, in this session unless it was paused, on the given model if provided, otherwise on the router's choice. When no other model can take the task, the limits it is waiting for are ignored and the preferred model is tried again.

### `list_models`

Returns every configured model:

| Field | Meaning |
|---|---|
| `id` | `<provider>/<model>` |
| `status` | `available`, `limited`, `capped`, `unavailable` or `checking`: the account has a usage cap and its usage was never read, so call again shortly. The answer never waits for a reading; otherwise it shows the last known status while a newer one is read. |
| `quota` | Remaining amount and unit, when the provider reports it. |
| `resets_at` | When the quota resets, when known. |
| `difficulty_range` | Easiest and hardest difficulty the router sends to this model. |
| `manual` | `true` when the router never picks this model: it runs only the tasks that force it. |
| `running_tasks` | How many tasks of every session use it now or wait for it. |
| `recent_completed`, `recent_failed` | How its tasks of the last 7 days ended; `partial` ones are not counted. A model that failed most of at least 5 tasks of one difficulty is passed over for that difficulty while another can take it. |

### `get_usage`

Besides the totals it returns `summary`, plain sentences about what the usage means in each provider's billing: the estimated share of a credit plan used in the current period, the windows of a subscription, money for pay-per-token models, and what Aurora cannot see. An agent asked "how much did this cost?" relays the summary: prepaid plans and free tiers show 0 dollars, and the credits are what runs out. `plans` carries the same as data.

Aggregates the append-only usage ledger.

| Input | Type | Notes |
|---|---|---|
| `since` | string | Optional RFC 3339 lower bound. |
| `until` | string | Optional RFC 3339 upper bound. |
| `model` | string | Optional model id filter, `<provider>/<model>`. |

Returns:

- `by_model`: one entry per model, each with `provider`, `model`, `input_tokens`, `output_tokens`, `reasoning_tokens`, `cache_read_tokens`, `cache_write_tokens`, `steps`, `cost_usd`, `duration_seconds`.
- `by_day`: the same totals grouped by day (`date` in YYYY-MM-DD UTC).

## Setup tools

An agent configures aurora-dispatch through these tools, so the user never edits the config file. Every change is validated, saved atomically to the config file and applied to the running server; other open sessions use it from their next tool call ([ADR-0026](adr/0026-live-configuration.md)). No tool accepts a secret: keys are referenced by file or variable name, and logins stay with the harness (`opencode auth login`).

| Tool | Does |
|---|---|
| `setup_status` | Models in preference order with status (as in `list_models`), key pools (keys, resting) and capped accounts with their last known usage and the reason they are blocked. It answers at once: `checking` on an account means its usage is being read in the background, so call again shortly if the figure is needed. Also `update_notice`, as in `submit_task`. |
| `discover_models` | What the harness can reach, grouped by provider with how many are already configured; with `provider` it lists that provider's ids. |
| `add_model` / `remove_model` | Edit the catalog. `add_model` takes `id`, `min`, `max`, optional `max_concurrent`, `manual` (the router never picks the model; it runs only the tasks that force it) and `position` (the order is the preference order: free models first). |
| `set_credentials` / `remove_credentials` | Register where a provider's keys come from: `provider`, `env` (the variable the harness reads) and `keys_file` (absolute path inside the user's home, one key per line) or `keys_env`. Returns only the number of keys. |
| `set_plan` / `remove_plan` | Tell Aurora how a provider is billed: `kind` `credits` (`credits_budget`, `renew_day`, optional `max_percent` hard cap, `rates` per model id in credits per token: `input` uncached, `cache_read`, `output`) or `subscription`. Needed for `get_usage` to say how much of a plan was used. |
| `set_account_cap` / `remove_account_cap` | Hard usage caps for a subscription account: `provider`, `type` (`claude` or `codex`), `config_dir`, `probe_model`, `session_percent`, `weekly_percent`. The `command` type runs a program, so it can only be set in the config file. |

## Errors

Errors carry a stable `code` and a human-readable `message`.

| Code | When |
|---|---|
| `invalid_argument` | A field is missing or malformed. |
| `invalid_workspace` | The workspace does not exist, is not a directory or is not absolute. |
| `no_models_configured` | No model is configured; ask the agent to connect one (`add_model`) or run `aurora-dispatch models add`. |
| `model_not_found` | The forced model is not configured. |
| `model_unavailable` | The forced model cannot run now and switching is not allowed. |
| `task_not_found` | Unknown task id. |
| `task_not_finished` | `get_result` on a task that is still running. |
| `invalid_state` | The operation does not fit the task's state. |
| `internal` | Unexpected failure. The message never leaks secrets. |

## Rules every tool must follow

1. A tool never blocks longer than documented. Long work is always a task.
2. No tool call leaves files in the workspace.
3. Secrets (API keys, tokens) never appear in inputs, outputs or logs.
4. Every tool has an end-to-end test against the real MCP transport.

## Server instructions

On connection the server sends MCP `instructions` to every client, so any agent learns the usage rule without editing its own configuration: after `submit_task`, do not end the turn while tasks run; call `wait_tasks` (optionally without ids) until nothing is pending, read each result with `get_result`, verify it, and only then answer the user. They also say what every worker is already told, so the caller does not repeat it, how to choose `role` and `testing`, and what to do with a `partial` task. The first rule is repeated in the `submit_task` and `wait_tasks` responses and tool descriptions. See `usage-for-agents.md`.
