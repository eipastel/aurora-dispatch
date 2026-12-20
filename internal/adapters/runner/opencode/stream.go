package opencode

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

// stream parses the NDJSON event stream of `opencode run --format json`.
type stream struct {
	reader   io.Reader
	model    string
	summary  strings.Builder
	lastText string
	usage    task.Usage
	steps    int
	limits   int
	// accountLimit is set when a limit error names the whole account.
	accountLimit bool
	detail       string
	files        []task.FileChange
	diffs        []string
	contents     map[string]string
	root         string // workspace root used to shorten tool paths.
}

// streamEvent is the subset of the event shape the runner needs.
type streamEvent struct {
	Type    string `json:"type"`
	Attempt int    `json:"attempt"`
	Error   *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Status  int    `json:"status"`
	} `json:"error"`
	Part *struct {
		Type  string  `json:"type"`
		Tool  string  `json:"tool"`
		Text  string  `json:"text"`
		Cost  float64 `json:"cost"`
		State *struct {
			Status string          `json:"status"`
			Input  json.RawMessage `json:"input"`
			Output string          `json:"output"`
		} `json:"state"`
		Tokens *struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	} `json:"part"`
}

// toolInput carries the fields the file-changing tools expose.
type toolInput struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	OldString string `json:"oldString"`
	NewString string `json:"newString"`
}

// newStream creates a stream over the runner's stdout. The workspace root is
// used to shorten absolute tool paths to workspace-relative ones.
func newStream(r io.Reader, model, workspace string) *stream {
	return &stream{reader: r, model: model, contents: map[string]string{}, root: workspace}
}

// pump reads every event until EOF.
func (s *stream) pump() error {
	scanner := bufio.NewScanner(s.reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev streamEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			continue // Not an event line; ignore.
		}
		s.consume(ev)
	}
	return nil
}

// consume folds one event into the outcome state.
func (s *stream) consume(ev streamEvent) {
	switch ev.Type {
	case "retry", "error":
		// A retry is the harness trying again; a final error event is the
		// harness giving up. Both carry the provider's reason.
		if ev.Error == nil {
			return
		}
		if isLimitSignal(ev.Error.Type, ev.Error.Status, ev.Error.Message) {
			s.limits++
			if isAccountLimit(ev.Error.Type, ev.Error.Message) {
				s.accountLimit = true
			}
		}
		s.detail = ev.Error.Message
	case "tool_use":
		s.consumeTool(ev)
	case "text":
		if ev.Part != nil && ev.Part.Text != "" {
			s.lastText = ev.Part.Text
			s.summary.WriteString(ev.Part.Text)
			s.summary.WriteString("\n")
		}
	case "step_finish":
		s.steps++
		if ev.Part != nil && ev.Part.Tokens != nil {
			t := ev.Part.Tokens
			s.usage.InputTokens += t.Input
			s.usage.OutputTokens += t.Output
			s.usage.ReasoningTokens += t.Reasoning
			s.usage.CacheReadTokens += t.Cache.Read
			s.usage.CacheWriteTokens += t.Cache.Write
		}
		if ev.Part != nil {
			s.usage.CostUSD += ev.Part.Cost
		}
	}
}

// consumeTool records file changes the harness tool events expose. Only the
// write and edit tools carry enough information; other tools are ignored,
// which makes the tracking best effort.
func (s *stream) consumeTool(ev streamEvent) {
	if ev.Part == nil || ev.Part.State == nil {
		return
	}
	switch ev.Part.Tool {
	case "write", "edit":
	default:
		return
	}
	var in toolInput
	if err := json.Unmarshal(ev.Part.State.Input, &in); err != nil || in.Path == "" {
		return
	}
	rel := s.relative(in.Path)
	if rel == "" {
		return
	}
	kind := "modified"
	if ev.Part.Tool == "write" {
		kind = "added"
	}
	s.files = append(s.files, task.FileChange{Path: rel, Change: kind})
	s.diffs = append(s.diffs, toolDiff(ev.Part.Tool, rel, in))
	if in.Content != "" {
		s.contents[rel] = in.Content
	}
}

// relative shortens an absolute tool path against the workspace root,
// returning "" for paths outside the workspace.
func (s *stream) relative(path string) string {
	rel, err := filepath.Rel(s.root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// outcome renders the stream state as an outcome. The status is provisional:
// the runner finalizes it from the process exit code.
func (s *stream) outcome() core.Outcome {
	status := core.OutcomeCompleted
	detail := s.detail
	if s.limits > 0 {
		detail = fmt.Sprintf("model %s hit its limit: %s", s.model, detail)
	}
	usage := s.usage
	usage.Steps = s.steps
	usage.Model = s.model
	return core.Outcome{
		Status:       status,
		Summary:      strings.TrimSpace(s.lastText),
		Detail:       detail,
		FilesChanged: dedupeFiles(s.files),
		Diff:         strings.Join(s.diffs, "\n"),
		Documents:    s.documents(),
		Usage:        usage,
		LimitSeen:    s.limits > 0,
		AccountLimit: s.accountLimit,
	}
}

// dedupeFiles keeps the last change kind per path, preserving first-seen
// order: a write followed by an edit of the same file collapses to one
// modified entry.
func dedupeFiles(files []task.FileChange) []task.FileChange {
	index := map[string]int{}
	out := make([]task.FileChange, 0, len(files))
	for _, f := range files {
		if i, ok := index[f.Path]; ok {
			out[i] = f
			continue
		}
		index[f.Path] = len(out)
		out = append(out, f)
	}
	return out
}

// documents renders the written file contents, sorted by path.
func (s *stream) documents() []task.Document {
	paths := make([]string, 0, len(s.contents))
	for p := range s.contents {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	docs := make([]task.Document, 0, len(paths))
	for _, p := range paths {
		docs = append(docs, task.Document{Path: p, Content: s.contents[p]})
	}
	return docs
}

// toolDiff synthesizes a small unified diff from what the tool exposed.
func toolDiff(tool, relPath string, in toolInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	switch tool {
	case "write":
		b.WriteString("new file mode\n")
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", countLines(in.Content))
		for _, line := range splitWriteLines(in.Content) {
			fmt.Fprintf(&b, "+%s\n", line)
		}
	case "edit":
		fmt.Fprintf(&b, "@@ -1,1 +1,1 @@\n")
		for _, line := range strings.Split(strings.TrimRight(in.OldString, "\n"), "\n") {
			fmt.Fprintf(&b, "-%s\n", line)
		}
		for _, line := range strings.Split(strings.TrimRight(in.NewString, "\n"), "\n") {
			fmt.Fprintf(&b, "+%s\n", line)
		}
	}
	return b.String()
}

// countLines counts the lines of a written content block.
func countLines(content string) int {
	if content == "" {
		return 0
	}
	n := strings.Count(content, "\n")
	if !strings.HasSuffix(content, "\n") {
		n++
	}
	return n
}

// splitWriteLines splits written content into diff lines.
func splitWriteLines(content string) []string {
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return nil
	}
	return strings.Split(content, "\n")
}

// isLimitSignal reports whether an error names quota exhaustion.
func isLimitSignal(errType string, status int, message string) bool {
	if status == 429 {
		return true
	}
	needle := strings.ToLower(strings.Join([]string{errType, message}, " "))
	for _, sign := range []string{
		"rate-limit", "rate limit", "ratelimit", "quota", "usage limit",
		"limit reached", "exceeded", "too many requests", "overloaded",
		"temporarily overloaded", "1305", "free-limit", "free usage",
	} {
		if strings.Contains(needle, sign) {
			return true
		}
	}
	return false
}

// isAccountLimit reports whether a limit error belongs to a whole
// subscription account (for example a ChatGPT plan) instead of one model.
func isAccountLimit(errType, message string) bool {
	needle := strings.ToLower(errType + " " + message)
	for _, sign := range []string{"chatgpt-limit", "subscription_sharing", "subscription sharing", "chatgpt usage limit"} {
		if strings.Contains(needle, sign) {
			return true
		}
	}
	return false
}

// tailBuffer keeps the tail of stderr for error reports.
type tailBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

// Write implements io.Writer, keeping only the last maxTailBytes.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	s := b.buf.String()
	if len(s) > maxTailBytes {
		s = s[len(s)-maxTailBytes:]
		b.buf.Reset()
		b.buf.WriteString(s)
	}
	return len(p), nil
}

// String returns the captured tail.
func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

const maxTailBytes = 8 * 1024
