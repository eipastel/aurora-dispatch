package task

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestStateTransitions(t *testing.T) {
	tests := []struct {
		from  State
		to    State
		legal bool
	}{
		{StateQueued, StateRunning, true},
		{StateQueued, StateCancelled, true},
		{StateQueued, StateCompleted, false},
		{StateQueued, StateFailed, true},
		{StatePausedByLimit, StateFailed, true},
		{StateRunning, StatePausedByLimit, true},
		{StateRunning, StateCompleted, true},
		{StateRunning, StateFailed, true},
		{StateRunning, StateCancelled, true},
		{StatePausedByLimit, StateRunning, true},
		{StatePausedByLimit, StateCancelled, true},
		{StatePausedByLimit, StateCompleted, false},
		{StateCompleted, StateRunning, false},
		{StateFailed, StateRunning, false},
		{StateCancelled, StateRunning, false},
	}
	for _, tt := range tests {
		if got := tt.from.CanTransition(tt.to); got != tt.legal {
			t.Errorf("%s->%s: got %v, want %v", tt.from, tt.to, got, tt.legal)
		}
	}
}

func TestStateFinal(t *testing.T) {
	for _, s := range []State{StateCompleted, StateFailed, StateCancelled} {
		if !s.Final() {
			t.Errorf("%s should be final", s)
		}
	}
	for _, s := range []State{StateQueued, StateRunning, StatePausedByLimit} {
		if s.Final() {
			t.Errorf("%s should not be final", s)
		}
	}
}

func TestParseDifficulty(t *testing.T) {
	for _, valid := range []string{"trivial", "easy", "medium", "hard", "critical"} {
		if _, err := ParseDifficulty(valid); err != nil {
			t.Errorf("ParseDifficulty(%q) failed: %v", valid, err)
		}
	}
	if _, err := ParseDifficulty("huge"); err == nil {
		t.Error("ParseDifficulty(huge) should fail")
	}
	crit, _ := ParseDifficulty("critical")
	rank, err := crit.Rank()
	if err != nil || rank != 4 {
		t.Errorf("critical rank = %d, %v", rank, err)
	}
}

func TestParseOutputKinds(t *testing.T) {
	kinds, err := ParseOutputKinds([]string{"code", "docs", "code"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(kinds) != 2 || kinds[0] != OutputCode || kinds[1] != OutputDocs {
		t.Errorf("got %v, want [code docs]", kinds)
	}
	if _, err := ParseOutputKinds([]string{"money"}); err == nil {
		t.Error("unknown kind should fail")
	}
}

func TestRequestValidate(t *testing.T) {
	ok := Request{
		Instructions: "do it",
		Workspace:    t.TempDir(),
		Outputs:      []string{"code"},
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	tests := []struct {
		name string
		mut  func(*Request)
		code string
	}{
		{"empty instructions", func(r *Request) { r.Instructions = " " }, "invalid_argument"},
		{"missing workspace", func(r *Request) { r.Workspace = "" }, "invalid_argument"},
		{"relative workspace", func(r *Request) { r.Workspace = "rel/path" }, "invalid_workspace"},
		{"bad hint", func(r *Request) { r.DifficultyHint = "huge" }, "invalid_argument"},
		{"bad output", func(r *Request) { r.Outputs = []string{"money"} }, "invalid_argument"},
		{"empty protected", func(r *Request) { r.ProtectedPaths = []string{" "} }, "invalid_argument"},
		{"absolute deliverable", func(r *Request) { r.Deliverables = []string{t.TempDir()} }, "invalid_argument"},
		{"escaping deliverable", func(r *Request) { r.Deliverables = []string{"../out"} }, "invalid_argument"},
		{"negative time limit", func(r *Request) { r.TimeLimit = -time.Second }, "invalid_argument"},
		{"time limit above 24h", func(r *Request) { r.TimeLimit = MaxTimeLimit + time.Second }, "invalid_argument"},
		{"tester that may not test", func(r *Request) { r.Role, r.Testing = "tester", "none" }, "invalid_argument"},
		{"tester with the default level", func(r *Request) { r.Role = "tester" }, ""},
		{"coder without tests", func(r *Request) { r.Role, r.Testing = "coder", "none" }, ""},
		{"time limit of exactly 24h", func(r *Request) { r.TimeLimit = 24 * time.Hour }, ""},
	}
	for _, tt := range tests {
		r := ok
		tt.mut(&r)
		err := r.Validate()
		if tt.code == "" {
			if err != nil {
				t.Errorf("%s: rejected: %v", tt.name, err)
			}
			continue
		}
		var te *Error
		if !errors.As(err, &te) || te.Code != tt.code {
			t.Errorf("%s: got %v, want code %s", tt.name, err, tt.code)
		}
	}
}

func TestCheckpointRoundTrip(t *testing.T) {
	cp := Checkpoint{
		Plan:         "write the parser",
		Done:         []string{"read the spec"},
		FilesTouched: []string{"parser.go"},
		Remaining:    []string{"write tests"},
		Note:         "watch the encoding",
		UpdatedAt:    time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	}
	data, err := cp.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	back, err := ParseCheckpoint(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if back.Plan != cp.Plan || back.Note != cp.Note || len(back.Done) != 1 {
		t.Errorf("round trip lost data: %+v", back)
	}
	if !back.UpdatedAt.Equal(cp.UpdatedAt) {
		t.Errorf("updated_at = %v, want %v", back.UpdatedAt, cp.UpdatedAt)
	}
}

func TestParseCheckpointPartial(t *testing.T) {
	cp, err := ParseCheckpoint([]byte(`{"plan": "half written`))
	if err == nil {
		t.Fatalf("partial JSON should fail, got %+v", cp)
	}
}

func TestCheckpointProgressLine(t *testing.T) {
	tests := []struct {
		name string
		cp   Checkpoint
		want string
	}{
		{"empty", Checkpoint{}, ""},
		{"plan only", Checkpoint{Plan: "planning"}, "planning"},
		{"counts", Checkpoint{Plan: "p", Done: []string{"a"}, Remaining: []string{"b", "c"}}, "p (done 1, remaining 2)"},
		{"note", Checkpoint{Plan: "p", Note: "n"}, "p — n"},
	}
	for _, tt := range tests {
		if got := tt.cp.ProgressLine(); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
	long := Checkpoint{Plan: string(make([]byte, 400))}
	if got := long.ProgressLine(); len(got) > 300 {
		t.Errorf("progress line too long: %d", len(got))
	}
}

func TestErrorCodeOf(t *testing.T) {
	if code := CodeOf(ErrTaskNotFound); code != "task_not_found" {
		t.Errorf("CodeOf sent = %s", code)
	}
	if code := CodeOf(errors.New("boom")); code != "internal" {
		t.Errorf("CodeOf plain = %s", code)
	}
	wrapped := fmt.Errorf("context: %w", ErrInvalidState)
	if code := CodeOf(wrapped); code != "invalid_state" {
		t.Errorf("CodeOf wrapped = %s", code)
	}
}

func TestProgressLineIsCutOnARuneBoundary(t *testing.T) {
	for pad := range 4 {
		line := Checkpoint{Plan: strings.Repeat("a", pad) + strings.Repeat("é", 200)}.ProgressLine()
		if !utf8.ValidString(line) || len(line) > 300 {
			t.Errorf("pad %d: invalid or too long line (%d bytes)", pad, len(line))
		}
	}
}
