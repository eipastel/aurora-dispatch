package claudecode

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/lines"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// UsageObserver receives the account usage reported while a worker runs and
// answers with the reason a hard cap was reached, or "".
type UsageObserver interface {
	// Observe records the usage of the provider's account in percent.
	Observe(provider string, sessionPercent, weeklyPercent float64) string
}

// event is the part of a stream-json line this adapter reads.
type event struct {
	Type    string `json:"type"`
	Result  string `json:"result"`
	IsError bool   `json:"is_error"`
	Turns   int    `json:"num_turns"`
	Usage   struct {
		Input        int64 `json:"input_tokens"`
		Output       int64 `json:"output_tokens"`
		CacheRead    int64 `json:"cache_read_input_tokens"`
		CacheCreated int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	Message struct {
		Content []block `json:"content"`
	} `json:"message"`
	RateLimit struct {
		Status  string `json:"status"`
		Windows map[string]struct {
			Utilization float64 `json:"utilization"`
			Status      string  `json:"status"`
		} `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
}

// block is one content block of an assistant message.
type block struct {
	Type string `json:"type"`
	Text string `json:"text"`
	Name string `json:"name"`
	// ID names a tool call; CallID and IsError belong to its result.
	ID      string `json:"id"`
	CallID  string `json:"tool_use_id"`
	IsError bool   `json:"is_error"`
	Input   struct {
		FilePath string `json:"file_path"`
		Content  string `json:"content"`
	} `json:"input"`
}

// stream accumulates one worker's event stream.
type stream struct {
	provider string
	root     string
	observer UsageObserver
	// cancel stops the worker when a cap is reached mid-run.
	cancel func()

	summary   string
	errText   string
	isError   bool
	usage     task.Usage
	rejected  bool
	capReason string
	changes   []task.FileChange
	contents  map[string]string
	// calls holds the file changes whose result has not arrived yet.
	calls map[string]block
	// skipped is told the size of each event line too long to read.
	skipped func(size int)
}

// newStream returns a stream for the given workspace root.
func newStream(provider, root string, observer UsageObserver, cancel func()) *stream {
	return &stream{provider: provider, root: root, observer: observer, cancel: cancel, contents: map[string]string{}, calls: map[string]block{}, skipped: func(int) {}}
}

// maxLineBytes bounds one event line kept in memory.
const maxLineBytes = 16 * 1024 * 1024

// pump reads events until the stream ends.
func (s *stream) pump(r io.Reader) error {
	return lines.Each(r, maxLineBytes, func(line []byte) {
		var ev event
		if json.Unmarshal(line, &ev) == nil {
			s.handle(ev)
		}
	}, s.skipped)
}

// handle folds one event into the stream state.
func (s *stream) handle(ev event) {
	switch ev.Type {
	case "assistant":
		for _, b := range ev.Message.Content {
			if b.Type == "tool_use" && b.Input.FilePath != "" {
				s.calls[b.ID] = b
			}
		}
	case "user":
		for _, b := range ev.Message.Content {
			if call, ok := s.calls[b.CallID]; ok && b.Type == "tool_result" {
				delete(s.calls, b.CallID)
				if !b.IsError {
					s.tool(call)
				}
			}
		}
	case "rate_limit_event":
		s.limit(ev)
	case "result":
		s.summary, s.isError = ev.Result, ev.IsError
		if ev.IsError {
			s.errText = ev.Result
		}
		s.usage.InputTokens, s.usage.OutputTokens = ev.Usage.Input, ev.Usage.Output
		s.usage.CacheReadTokens, s.usage.CacheWriteTokens = ev.Usage.CacheRead, ev.Usage.CacheCreated
		s.usage.Steps = ev.Turns
	}
}

// limit tracks the account windows and stops the worker at a hard cap.
func (s *stream) limit(ev event) {
	if ev.RateLimit.Status == "rejected" {
		s.rejected = true
	}
	five, seven := ev.RateLimit.Windows["five_hour"], ev.RateLimit.Windows["seven_day"]
	for _, w := range ev.RateLimit.Windows {
		if w.Status == "rejected" {
			s.rejected = true
		}
	}
	if s.observer == nil || s.capReason != "" {
		return
	}
	if reason := s.observer.Observe(s.provider, five.Utilization*100, seven.Utilization*100); reason != "" {
		s.capReason = reason
		if s.cancel != nil {
			s.cancel()
		}
	}
}

// tool records the file a successful write or edit call touched.
func (s *stream) tool(b block) {
	rel := s.relative(b.Input.FilePath)
	if rel == "" {
		return
	}
	switch b.Name {
	case "Write":
		s.contents[rel] = b.Input.Content
		s.changes = mergeChange(s.changes, rel, task.ChangeAdded)
	case "Edit", "MultiEdit", "NotebookEdit":
		// What an earlier write left is no longer the content of the file.
		delete(s.contents, rel)
		s.changes = mergeChange(s.changes, rel, task.ChangeModified)
	}
}

// relative maps an absolute path to a workspace-relative slash path, or ""
// when it lies outside the workspace.
func (s *stream) relative(path string) string {
	rel, err := filepath.Rel(s.root, filepath.FromSlash(path))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// mergeChange keeps one entry per path; a later edit of an added file stays
// added.
func mergeChange(list []task.FileChange, path, change string) []task.FileChange {
	for i := range list {
		if list[i].Path == path {
			if list[i].Change != task.ChangeAdded {
				list[i].Change = change
			}
			return list
		}
	}
	return append(list, task.FileChange{Path: path, Change: change})
}

// outcome renders the state as an outcome; the runner finalizes the status.
func (s *stream) outcome(model string) core.Outcome {
	paths := make([]string, 0, len(s.contents))
	for p := range s.contents {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	docs := make([]task.Document, 0, len(paths))
	for _, p := range paths {
		docs = append(docs, task.Document{Path: p, Content: s.contents[p]})
	}
	status := core.OutcomeCompleted
	detail := ""
	switch {
	case s.capReason != "":
		status, detail = core.OutcomeLimitHit, fmt.Sprintf("hard usage cap of %s: %s", s.provider, s.capReason)
	case s.isError:
		status, detail = core.OutcomeFailed, s.errText
		if isLimitText(s.errText) || s.rejected {
			status = core.OutcomeLimitHit
		}
	}
	u := s.usage
	u.Model = model
	return core.Outcome{
		Status:       status,
		Summary:      s.summary,
		Detail:       detail,
		FilesChanged: s.changes,
		Documents:    docs,
		Usage:        u,
		LimitSeen:    status == core.OutcomeLimitHit,
		// Every Claude limit belongs to the whole account.
		AccountLimit: status == core.OutcomeLimitHit,
	}
}

// isLimitText reports whether an error text names quota exhaustion.
func isLimitText(text string) bool {
	lower := strings.ToLower(text)
	for _, sign := range []string{"usage limit", "rate limit", "limit reached", "hit your limit", "quota", "too many requests", "429", "overloaded"} {
		if strings.Contains(lower, sign) {
			return true
		}
	}
	return false
}
