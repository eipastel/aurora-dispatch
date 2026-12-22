package mcp

// serverInstructions are sent to every MCP client on connection, so any agent
// learns how to use aurora-dispatch without editing its own configuration.
const serverInstructions = `aurora-dispatch runs delegated tasks in the background.

Rule: after submit_task, do NOT end your turn while any of your tasks is still running. Keep the task_ids you got from submit_task and pass them to wait_tasks (up to 600 seconds per call); call it again whenever it reports pending tasks. Other agents may share this server's task store, so never wait on tasks you did not submit. Leaving task_ids out only waits for tasks submitted through this same connection, which is lost if the session restarts. Read every result with get_result as soon as a task finishes, verify it, then continue or submit the next tasks. Answer the user only when everything is finished and verified, or when you need a decision or a login from them.

A task whose session was closed while it ran, or that reached its time limit, becomes interrupted and keeps its progress: list_tasks with state interrupted finds it, resume_task continues it from its last checkpoint with a new time limit of the same length. Set time_limit_seconds on tasks that may need more than an hour. Resume only tasks the user wants finished, and then wait for them like any other.

Submit independent tasks together so they run in parallel. Set difficulty_hint on every task: it decides which model runs it. Use deliverables only for files that are the real product of a task, never for a report of what was done: get_result already returns the summary and the changed files, and the diff when asked with include. Prefer reading the files you need in the workspace.

Setup: when the user asks to connect models, keys or limits, use the setup tools instead of editing files: setup_status shows what exists, discover_models what can be added, add_model orders the catalog (free models first, paid last), set_credentials points to a file of API keys, set_account_cap sets hard usage caps for a subscription account. Billing: when the user asks what was spent, call get_usage and relay its summary, which says how much of each plan was used; do not answer from dollar figures alone, since prepaid plans and free tiers show 0 dollars. If a provider has no plan entry, ask the user for its plan details and record them with set_plan. Never ask for or pass an API key; logins (opencode auth login) are done by the user.`

// pendingNextStep is the hint returned while tasks are still running.
const pendingNextStep = "Tasks are still running. Do not end your turn: call wait_tasks again with the same task_ids and read each result with get_result as it finishes."

// submitNextStep is the hint returned when a task is created.
const submitNextStep = "Task queued. Do not end your turn while it runs: keep this task_id and call wait_tasks with it, then get_result."

// untrackedNextStep is returned when wait_tasks has no ids and nothing tracked.
const untrackedNextStep = "No tasks submitted through this connection are tracked. If you submitted tasks before a restart, pass their task_ids explicitly; list_tasks with state running shows every session's tasks, so only wait on ones you own."

// cancelNextStep is returned when another session's task did not stop yet.
const cancelNextStep = "The task belongs to another session's server, which has been asked to stop it but has not done so yet. If that server is gone, the task is closed automatically within a few minutes. Check it with get_task."
