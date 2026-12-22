package claudecode

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// exit is a fake non-zero exit.
type exit struct{}

func (exit) Error() string { return "exit status 1" }
func (exit) ExitCode() int { return 1 }

// fake imitates the claude command line.
type fake struct {
	command, scope string
	changes        []string
}

func (f *fake) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	switch args[1] {
	case "get":
		if f.command == "" {
			return []byte("not found"), exit{}
		}
		return []byte("aurora-dispatch:\r\n  Scope: " + f.scope + " config\r\n  Command: " + f.command + "\r\n"), nil
	case "add":
		if f.command != "" && f.scope == "User" {
			return []byte("already exists"), exit{}
		}
		f.command, f.scope = args[len(args)-1], "User"
	case "remove":
		f.command = ""
	}
	f.changes = append(f.changes, args[1])
	return nil, nil
}

func found(name string) (string, error) { return name, nil }

func TestInstallAndUninstall(t *testing.T) {
	tests := []struct {
		name    string
		start   fake
		changes []string
	}{
		{"fresh", fake{}, []string{"add", "remove"}},
		{"replaces an older one", fake{command: "old", scope: "User"}, []string{"remove", "add", "remove"}},
		{"already there", fake{command: "new", scope: "User"}, []string{"remove"}},
		{"only in another scope", fake{command: "new", scope: "Local"}, []string{"add", "remove"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, ctx := tt.start, context.Background()
			in := New(f.run, found)
			if err := in.Install(ctx, "new"); err != nil {
				t.Fatal(err)
			}
			if got, ok, err := in.Registered(ctx); got != "new" || !ok || err != nil {
				t.Fatalf("registered = %q %v %v", got, ok, err)
			}
			for range 2 {
				if err := in.Uninstall(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if !slices.Equal(f.changes, tt.changes) {
				t.Errorf("changes = %s", strings.Join(f.changes, ","))
			}
		})
	}
}
