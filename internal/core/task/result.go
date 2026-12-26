package task

// ResultBundle is the final output of a task, kept in the store and never in
// the workspace.
type ResultBundle struct {
	// Summary says what was done and what to know.
	Summary string
	// FilesChanged lists the files that changed: what the harness tool events
	// say plus what git found. Best effort: see docs/mcp-tools.md.
	FilesChanged []FileChange
	// Diff collects the per-file diffs the harness exposed, best effort.
	Diff string
	// Documents lists generated documents with their content.
	Documents []Document
	// Usage reports the consumption of every worker attempt.
	Usage []Usage
	// Handoffs lists the model changes the task went through.
	Handoffs []HandoffRecord
}

// FileChange describes one changed file.
type FileChange struct {
	// Path is relative to the workspace, slash-separated.
	Path string
	// Change is "added", "modified" or "deleted".
	Change string
	// Source is SourceGit when only git noticed the change, and empty when the
	// worker's own tool events reported it.
	Source string
}

// SourceGit marks a change found by comparing the workspace before and after
// the run. Somebody else working there at the same time may have made it.
const SourceGit = "git"

// The change kinds reported in FileChange.
const (
	// ChangeAdded means the file did not exist before.
	ChangeAdded = "added"
	// ChangeModified means the content changed.
	ChangeModified = "modified"
	// ChangeDeleted means the file is gone.
	ChangeDeleted = "deleted"
)

// Document is one generated document returned with its content.
type Document struct {
	// Path is relative to the workspace, slash-separated.
	Path string
	// Content is the full document text.
	Content string
}

// Usage reports what one worker attempt consumed. Token counts and cost come
// from the harness event stream; cost is zero when the harness reports none.
type Usage struct {
	// Provider is the provider part of the model id, for example "zai".
	Provider string
	// Model is the full model id, <provider>/<model>.
	Model string
	// InputTokens counts prompt tokens.
	InputTokens int64
	// OutputTokens counts generated tokens.
	OutputTokens int64
	// ReasoningTokens counts reasoning tokens the model spent.
	ReasoningTokens int64
	// CacheReadTokens counts tokens read from the prompt cache.
	CacheReadTokens int64
	// CacheWriteTokens counts tokens written to the prompt cache.
	CacheWriteTokens int64
	// Steps counts the model steps (tool-call rounds) of the attempt.
	Steps int
	// CostUSD is the cost in USD the harness reported, 0 when unknown.
	CostUSD float64
	// DurationSeconds is the wall time of the attempt.
	DurationSeconds float64
}

// Add accumulates another usage entry into this one.
func (u *Usage) Add(other Usage) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.ReasoningTokens += other.ReasoningTokens
	u.CacheReadTokens += other.CacheReadTokens
	u.CacheWriteTokens += other.CacheWriteTokens
	u.Steps += other.Steps
	u.CostUSD += other.CostUSD
	u.DurationSeconds += other.DurationSeconds
}
