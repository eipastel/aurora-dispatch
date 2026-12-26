package core

import "testing"

func TestSplitStatus(t *testing.T) {
	cases := []struct {
		in      string
		clean   string
		verdict verdict
		reason  string
	}{
		{"did it\nAURORA-STATUS: DONE", "did it", verdictDone, ""},
		{"did half\n\nAURORA-STATUS: INCOMPLETE - tests still fail\n", "did half", verdictIncomplete, "tests still fail"},
		{"could not start\nAURORA-STATUS: BLOCKED - no such branch", "could not start", verdictBlocked, "no such branch"},
		{"no marker at all", "no marker at all", verdictDone, ""},
		{"aurora-status: incomplete", "", verdictIncomplete, ""},
		{"", "", verdictDone, ""},
		{"marker in the middle AURORA-STATUS: INCOMPLETE\nand more text", "marker in the middle AURORA-STATUS: INCOMPLETE\nand more text", verdictDone, ""},
	}
	for _, c := range cases {
		clean, v, reason := splitStatus(c.in)
		if clean != c.clean || v != c.verdict || reason != c.reason {
			t.Errorf("splitStatus(%q) = %q, %v, %q; want %q, %v, %q", c.in, clean, v, reason, c.clean, c.verdict, c.reason)
		}
	}
}
