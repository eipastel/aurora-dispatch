package core

import "testing"

func TestSplitStatus(t *testing.T) {
	cases := []struct {
		in         string
		clean      string
		incomplete bool
		reason     string
	}{
		{"did it\nAURORA-STATUS: DONE", "did it", false, ""},
		{"did half\n\nAURORA-STATUS: INCOMPLETE - tests still fail\n", "did half", true, "tests still fail"},
		{"no marker at all", "no marker at all", false, ""},
		{"aurora-status: incomplete", "", true, ""},
		{"marker in the middle AURORA-STATUS: INCOMPLETE\nand more text", "marker in the middle AURORA-STATUS: INCOMPLETE\nand more text", false, ""},
	}
	for _, c := range cases {
		clean, incomplete, reason := splitStatus(c.in)
		if clean != c.clean || incomplete != c.incomplete || reason != c.reason {
			t.Errorf("splitStatus(%q) = %q, %v, %q; want %q, %v, %q", c.in, clean, incomplete, reason, c.clean, c.incomplete, c.reason)
		}
	}
}
