package mcp

import (
	"fmt"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// serverInstructions are sent to every MCP client on connection, so any agent
// learns how to use aurora-dispatch without editing its own configuration.
const serverInstructions = `aurora-dispatch runs delegated tasks in the background.

Rule: after submit_task, do NOT end your turn while any of your tasks is still running. Keep the task_ids you got from submit_task and pass them to wait_tasks (up to 600 seconds per call); call it again whenever it reports pending tasks. Other agents may share this server's task store, so never wait on tasks you did not submit. Leaving task_ids out only waits for tasks submitted through this same connection, which is lost if the session restarts. Read every result with get_result as soon as a task finishes, verify it, then continue or submit the next tasks. Answer the user only when everything is finished and verified, or when you need a decision or a login from them.

A partial task delivered useful work and says in missing what is left. Read its result, check the work in the workspace and decide: accept it, do the rest yourself, or resume_task to have a worker do only what is missing. It is not a failure, so do not start it over.

A task whose session was closed while it ran, or that reached its time limit, becomes interrupted and keeps its progress: list_tasks with state interrupted finds it, resume_task continues it from its last checkpoint with a new time limit of the same length. One run may take 4 hours unless configured otherwise; set time_limit_seconds for more or less. Resume only tasks the user wants finished, and then wait for them like any other.

Submit independent tasks together so they run in parallel. Set on every task:
- difficulty_hint: it decides which model runs it.
- role: the specialist that does it: coder, reviewer, tester or writer. Each one knows how to study the project, do that work well and check it.
- testing: none, build, focused (default) or full. Writing code must not wait for tests: when several workers write code at once, use none or build, and when all of them are done run the tests once, yourself or with one tester task. Use full only for that final check. The level wins over your text, so never ask in the instructions for a check the level forbids. A tester needs focused or full: with none it is refused.

Instructions need only what is specific to the task: the goal, the scope, the files that belong to other workers and how to tell it is done. Do not repeat what every worker is already told: read and follow the project's AGENTS.md or CLAUDE.md, its documents and its skills, reuse what exists, no report files, no questions, no git stash or other command that touches the work of others, commit or push only when asked. Ask for a commit in the instructions if you want one. Put rules that hold for every task of a project in its AGENTS.md. Write the task itself in the instructions instead of pointing to a file with it. A worker writes only inside its workspace, so do not ask for files outside it, and prepare what a new worktree needs (installed dependencies, imported assets) before you submit a task that has to build or test there.

files_changed lists what the worker's tools reported and, in a git repository, everything else that changed while it ran; source git marks the latter, which another session in the same workspace may have made. Use deliverables only for files that are the real product of a task, never for a report of what was done: get_result already returns the summary and the changed files, and the diff when asked with include. Prefer reading the files you need in the workspace.

Setup: when the user asks to connect models, keys or limits, use the setup tools instead of editing files: setup_status shows what exists, discover_models what can be added, add_model orders the catalog (free models first, paid last), set_credentials points to a file of API keys, set_account_cap sets hard usage caps for a subscription account. Billing: when the user asks what was spent, call get_usage and relay its summary, which says how much of each plan was used; do not answer from dollar figures alone, since prepaid plans and free tiers show 0 dollars. If a provider has no plan entry, ask the user for its plan details and record them with set_plan. Never ask for or pass an API key; logins (opencode auth login) are done by the user.`

// pendingNextStep is the hint returned while tasks are still running.
const pendingNextStep = "Tasks are still running. Do not end your turn: call wait_tasks again with the same task_ids and read each result with get_result as it finishes."

// submitNextStep is the hint returned when a task is created.
const submitNextStep = "Task queued. Do not end your turn while it runs: keep this task_id and call wait_tasks with it, then get_result."

// untrackedNextStep is returned when wait_tasks has no ids and nothing tracked.
const untrackedNextStep = "No tasks submitted through this connection are tracked. If you submitted tasks before a restart, pass their task_ids explicitly; list_tasks with state running shows every session's tasks, so only wait on ones you own."

// resumableNextStep is returned when nothing is pending but a task can go on.
const resumableNextStep = "Some tasks are partial or interrupted. Read each with get_result: missing or error says what is left. Accept the work, finish it yourself, or call resume_task to continue from the checkpoint; do not submit the whole task again."

// submitHint is the hint returned when a task is created.
func submitHint(t task.Task) string {
	if t.DifficultyHint != "" {
		return submitNextStep
	}
	return fmt.Sprintf("%s No difficulty_hint was given, so the server guessed %s; set it next time.", submitNextStep, t.EstimatedDifficulty)
}

// cancelNextStep is returned when another session's task did not stop yet.
const cancelNextStep = "The task belongs to another session's server, which has been asked to stop it but has not done so yet. If that server is gone, the task is closed automatically within a few minutes. Check it with get_task."
