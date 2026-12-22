package codex

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// exit is a fake non-zero exit.
type exit struct{}

func (exit) Error() string { return "exit status 1" }
func (exit) ExitCode() int { return 1 }

func found(name string) (string, error) { return name, nil }

func TestRegistered(t *testing.T) {
	tests := []struct {
		name, out   string
		err         error
		command     string
		ok, wantErr bool
	}{
		{name: "present", out: `{"transport":{"type":"stdio","command":"bin","args":[]}}`, command: "bin", ok: true},
		{name: "absent", err: exit{}},
		{name: "cannot run", err: errors.New("no such file"), wantErr: true},
		{name: "garbage", out: "secret=1", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := New(func(context.Context, string, ...string) ([]byte, error) {
				return []byte(tt.out), tt.err
			}, found)
			command, ok, err := in.Registered(context.Background())
			if command != tt.command || ok != tt.ok || (err != nil) != tt.wantErr {
				t.Fatalf("got %q %v %v", command, ok, err)
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Errorf("output leaked: %v", err)
			}
		})
	}
}

func TestChanges(t *testing.T) {
	var calls []string
	in := New(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[1] == "get" {
			return []byte("absent"), exit{}
		}
		return []byte(" disk full \n"), exit{}
	}, found)
	err := in.Install(context.Background(), "bin")
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("install error = %v", err)
	}
	if err := in.Uninstall(context.Background()); err != nil {
		t.Errorf("uninstall of an absent server: %v", err)
	}
	want := "mcp add aurora-dispatch -- bin|mcp get aurora-dispatch --json"
	if got := strings.Join(calls, "|"); got != want {
		t.Errorf("calls = %s", got)
	}
}
