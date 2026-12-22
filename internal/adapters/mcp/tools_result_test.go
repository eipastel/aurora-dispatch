package mcp

import (
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core/task"
)

func TestResultContentsComeOnlyOnRequest(t *testing.T) {
	bundle := task.ResultBundle{
		Summary: "done", Diff: "+hello\n",
		FilesChanged: []task.FileChange{{Path: "a.md", Change: "added"}},
		Documents:    []task.Document{{Path: "a.md", Content: "hello"}},
	}
	tests := []struct {
		include       []string
		diff, content string
	}{
		{nil, "", ""},
		{[]string{"diff"}, "+hello\n", ""},
		{[]string{"documents"}, "", "hello"},
		{[]string{"diff", "documents"}, "+hello\n", "hello"},
	}
	for _, tt := range tests {
		out := newResultOut(bundle, tt.include)
		if out.Diff != tt.diff || out.Documents[0].Content != tt.content {
			t.Errorf("include %v: diff = %q, content = %q", tt.include, out.Diff, out.Documents[0].Content)
		}
		if out.DiffBytes != 7 || out.Documents[0].Bytes != 5 || len(out.FilesChanged) != 1 || out.Truncated {
			t.Errorf("include %v: %+v", tt.include, out)
		}
	}
}

func TestResultContentsAreCut(t *testing.T) {
	long := strings.Repeat("a line of text\n", 10_000)
	out := newResultOut(task.ResultBundle{
		Diff:      long,
		Documents: []task.Document{{Path: "a", Content: long}, {Path: "b", Content: long}},
	}, []string{"diff", "documents"})
	documents := len(out.Documents[0].Content) + len(out.Documents[1].Content)
	if !out.Truncated || len(out.Diff) > maxContentBytes || documents > maxContentBytes {
		t.Errorf("truncated = %v, diff %d bytes, documents %d bytes", out.Truncated, len(out.Diff), documents)
	}
	if !strings.HasSuffix(out.Diff, "text\n") || out.DiffBytes != len(long) {
		t.Errorf("diff ends with %q, size %d", out.Diff[len(out.Diff)-10:], out.DiffBytes)
	}
	if got := cut("ação", 2); got != "a" {
		t.Errorf("cut inside a character: %q", got)
	}
}
