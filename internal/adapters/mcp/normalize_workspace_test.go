package mcp

import (
	"path/filepath"
	"testing"
)

func TestNormalizeWorkspace(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		dir:                              dir,
		dir + string(filepath.Separator): dir,
		filepath.ToSlash(dir):            dir,
		filepath.ToSlash(dir) + "/":      dir,
		"relative/path":                  "relative/path",
		"":                               "",
	}
	for in, want := range cases {
		if got := normalizeWorkspace(in); got != want {
			t.Errorf("normalizeWorkspace(%q) = %q, want %q", in, got, want)
		}
	}
}
