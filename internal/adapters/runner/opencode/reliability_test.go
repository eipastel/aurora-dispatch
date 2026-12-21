package opencode

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestStreamKeepsReadingAfterAnOversizedLine(t *testing.T) {
	events := `{"type":"text","part":{"type":"text","text":"` + strings.Repeat("x", maxLineBytes) + `"}}` + "\n" +
		`{"type":"text","part":{"type":"text","text":"after"}}` + "\n"
	r := strings.NewReader(events)
	s := newStream(r, "a/b", t.TempDir())
	if err := s.pump(); err != nil {
		t.Fatalf("pump: %v", err)
	}
	if r.Len() != 0 {
		t.Errorf("%d bytes left unread: the worker would block on stdout", r.Len())
	}
	if got := s.outcome().Summary; got != "after" {
		t.Errorf("summary = %.20q, want after", got)
	}
}

func TestTruncateCutsOnRuneBoundary(t *testing.T) {
	tests := []struct {
		name, in string
		max      int
		want     string
	}{
		{"short", "olá", 10, "olá"},
		{"ascii", "abcdef", 3, "abc..."},
		{"inside two bytes", "olá!", 3, "ol..."},
		{"inside four bytes", "a\U0001F600b", 3, "a..."},
		{"zero", "é", 1, "..."},
	}
	for _, tt := range tests {
		got := truncate(tt.in, tt.max)
		if got != tt.want || !utf8.ValidString(got) {
			t.Errorf("%s: truncate = %q, want %q", tt.name, got, tt.want)
		}
	}
}
