package mcp

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// registerTools adds every tool of docs/mcp-tools.md to the server.
func (s *Server) registerTools() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "submit_task",
		Description: "Create a task and return immediately. The worker runs in the given workspace with its harness's own coding instructions plus the worker rules, and reads the project's AGENTS.md or CLAUDE.md by itself. Set role, testing and difficulty_hint. Deliverables are only for files that are the real product of the task: never ask for a report or summary file, get_result already returns the summary, the changed files and, on request, the diff.",
	}, s.submitTask)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "get_task",
		Description: "Return the current state and summary of one task.",
	}, s.getTask)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "list_tasks",
		Description: "Return the summaries of the newest tasks of every session, optionally filtered by state, and the total that match.",
	}, s.listTasks)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "wait_tasks",
		Description: "Block until the given tasks (pass the ids from submit_task) reach the requested condition or the timeout passes. A partial task delivered useful work and says in missing what is left. If it reports pending tasks, call it again; do not end your turn while tasks run.",
	}, s.waitTasks)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "get_result",
		Description: "Return the result of a finished task: the summary, the changed files (source git marks those only git noticed, which another session in the same workspace may have made), usage and handoffs. The diff and the document contents come only when asked for with include, because the files are already in the workspace.",
	}, s.getResult)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "cancel_task",
		Description: "Stop a task of any session and return its final state. The workspace is left as the worker left it.",
	}, s.cancelTask)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "resume_task",
		Description: "Continue from its last checkpoint a task that is interrupted (its session was closed or it reached its time limit) or partial (to do what is missing), or one paused by a model limit, on the given model or on the router's choice.",
	}, s.resumeTask)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "list_models",
		Description: "Return every configured model with status, quota and running task counts. It answers at once with the last known status; checking means the account usage is being read, so call again shortly if you need the figure.",
	}, s.listModels)

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "get_usage",
		Description: "Aggregate the usage ledger by model and by day, with optional since/until/model filters. The summary field explains what the usage means in each provider's own billing (share of a credit plan, subscription windows, money): when the user asks what was spent, relay the summary instead of only the dollar figures, because prepaid plans and free tiers show 0 dollars.",
	}, s.getUsage)
}
