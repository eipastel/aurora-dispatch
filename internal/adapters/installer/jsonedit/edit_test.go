package jsonedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, content string) Entry {
	t.Helper()
	file := filepath.Join(t.TempDir(), "settings.json")
	if content != "" {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Entry{File: file, Path: []string{"servers", "aurora-dispatch"}}
}

func read(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return string(data)
}

func TestSetAndDelete(t *testing.T) {
	const other = `{"zeta":1.50,"servers":{"b":{"u":"<a&b>\u0041"}},"alpha":1e3}`
	tests := []struct {
		name, before, set, deleted string
	}{
		{
			name:    "keeps order and value bytes",
			before:  other,
			set:     "{\n  \"zeta\": 1.50,\n  \"servers\": {\n    \"b\": {\n      \"u\": \"<a&b>\\u0041\"\n    },\n    \"aurora-dispatch\": \"x<y\"\n  },\n  \"alpha\": 1e3\n}\n",
			deleted: "{\n  \"zeta\": 1.50,\n  \"servers\": {\n    \"b\": {\n      \"u\": \"<a&b>\\u0041\"\n    }\n  },\n  \"alpha\": 1e3\n}\n",
		},
		{
			name:    "creates a missing file",
			set:     "{\n  \"servers\": {\n    \"aurora-dispatch\": \"x<y\"\n  }\n}\n",
			deleted: "{\n  \"servers\": {}\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := write(t, tt.before)
			if err := e.Set("x<y", "hint"); err != nil {
				t.Fatal(err)
			}
			if got := read(t, e.File); got != tt.set {
				t.Fatalf("after set:\n%s", got)
			}
			if got := read(t, e.File+BackupSuffix); got != tt.before {
				t.Fatalf("backup after set: %q", got)
			}
			if err := e.Set("x<y", "hint"); err != nil {
				t.Fatal(err)
			}
			if got := read(t, e.File+BackupSuffix); got != tt.before {
				t.Fatalf("a second set wrote: %q", got)
			}
			if err := e.Delete("hint"); err != nil {
				t.Fatal(err)
			}
			if got := read(t, e.File); got != tt.deleted {
				t.Fatalf("after delete:\n%s", got)
			}
			if got := read(t, e.File+BackupSuffix); got != tt.set {
				t.Fatalf("backup after delete: %q", got)
			}
		})
	}
}

func TestUnreadableFiles(t *testing.T) {
	tests := []struct {
		name, content string
		getFails      bool
		deleteFails   bool
	}{
		{"comment with entry", "{// c\n\"servers\":{\"aurora-dispatch\":1}}", true, true},
		{"comment without entry", "{// c\n}", false, false},
		{"trailing comma", `{"servers":{"aurora-dispatch":1,}}`, true, true},
		{"not an object", `["aurora-dispatch"]`, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := write(t, tt.content)
			if _, ok, err := e.Get(); ok || (err != nil) != tt.getFails {
				t.Errorf("get: ok=%v err=%v", ok, err)
			}
			if err := e.Delete("remove it"); (err != nil) != tt.deleteFails {
				t.Errorf("delete: %v", err)
			}
			err := e.Set(2, "add it by hand")
			if err == nil || !strings.Contains(err.Error(), e.File) || !strings.Contains(err.Error(), "add it by hand") {
				t.Errorf("set: %v", err)
			}
			if got := read(t, e.File); got != tt.content {
				t.Errorf("file changed: %q", got)
			}
			if _, err := os.Stat(e.File + BackupSuffix); err == nil {
				t.Error("backup written without a change")
			}
		})
	}
}
