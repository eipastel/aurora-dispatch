package opencode

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/lines"
	"github.com/eipastel/aurora-dispatch/internal/adapters/runner/transient"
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
	// errType and errStatus belong to the last error event, like detail.
	errType   string
	errStatus int
	files     []task.FileChange
	diffs     []string
	contents  map[string]string
	root      string // workspace root used to shorten tool paths.
	// skipped is told the size of each event line too long to read.
	skipped func(size int)
}

// maxLineBytes bounds one event line kept in memory.
const maxLineBytes = 4 * 1024 * 1024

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
			Status   string          `json:"status"`
			Input    json.RawMessage `json:"input"`
			Output   string          `json:"output"`
			Metadata struct {
				Metadata struct {
					Files []patchedFile `json:"files"`
				} `json:"metadata"`
			} `json:"metadata"`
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

// newStream creates a stream over the runner's stdout. The workspace root is
// used to shorten absolute tool paths to workspace-relative ones.
func newStream(r io.Reader, model, workspace string) *stream {
	return &stream{reader: r, model: model, contents: map[string]string{}, root: workspace, skipped: func(int) {}}
}

// pump reads every event until EOF.
func (s *stream) pump() error {
	return lines.Each(s.reader, maxLineBytes, func(line []byte) {
		var ev streamEvent
		if json.Unmarshal(line, &ev) == nil { // Anything else is noise.
			s.consume(ev)
		}
	}, s.skipped)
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
		s.errType, s.errStatus = ev.Error.Type, ev.Error.Status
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

// transient reports whether the last error event names a provider or
// connection failure.
func (s *stream) transient() bool {
	// Without an error event detail is empty and nothing matches.
	return transient.Is(s.errStatus, s.errType+": "+s.detail)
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
