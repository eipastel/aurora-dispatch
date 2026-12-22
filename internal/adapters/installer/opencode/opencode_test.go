package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func missing(string) (string, error) { return "", errors.New("not found") }

func TestConfigFiles(t *testing.T) {
	const entry = `{"mcp":{"servers":{"aurora-dispatch":{"type":"local","command":["bin"]}}}}`
	tests := []struct {
		name, file, content, command string
		ok, fails                    bool
	}{
		{name: "no file"},
		{name: "json", file: "opencode.json", content: entry, command: "bin", ok: true},
		{name: "jsonc without comments", file: "opencode.jsonc", content: entry, command: "bin", ok: true},
		{name: "comments", file: "opencode.jsonc", content: "// mine\n" + entry, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, ctx := t.TempDir(), context.Background()
			if tt.file != "" {
				if err := os.WriteFile(filepath.Join(dir, tt.file), []byte(tt.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			in := New(nil, missing, dir)
			command, ok, err := in.Registered(ctx)
			if command != tt.command || ok != tt.ok || (err != nil) != tt.fails {
				t.Fatalf("registered = %q %v %v", command, ok, err)
			}
			if err := in.Uninstall(ctx); (err != nil) != tt.fails {
				t.Fatalf("uninstall: %v", err)
			}
			if tt.fails {
				return
			}
			if _, ok, _ := in.Registered(ctx); ok {
				t.Error("still registered")
			}
		})
	}
}

func TestInstallAndConfigDir(t *testing.T) {
	var got string
	in := New(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		got = strings.Join(args, " ")
		return nil, nil
	}, func(name string) (string, error) { return name, nil }, t.TempDir())
	if err := in.Install(context.Background(), "bin"); err != nil {
		t.Fatal(err)
	}
	if got != "mcp add --global aurora-dispatch -- bin" {
		t.Errorf("args = %s", got)
	}
	if want := filepath.Join("h", ".config", "opencode"); ConfigDir("h", "") != want {
		t.Errorf("default dir = %s", ConfigDir("h", ""))
	}
	if want := filepath.Join("x", "opencode"); ConfigDir("h", "x") != want {
		t.Errorf("xdg dir = %s", ConfigDir("h", "x"))
	}
}
