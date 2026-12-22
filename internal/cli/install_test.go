package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// fakeAgent is an in-memory core.Installer.
type fakeAgent struct {
	name, command string
	absent        bool
	fail          error
}

func (f *fakeAgent) Name() string   { return f.name }
func (f *fakeAgent) Detected() bool { return !f.absent }

func (f *fakeAgent) Registered(context.Context) (string, bool, error) {
	return f.command, f.command != "", nil
}

func (f *fakeAgent) Install(_ context.Context, command string) error {
	if f.fail == nil {
		f.command = command
	}
	return f.fail
}

func (f *fakeAgent) Uninstall(context.Context) error {
	if f.fail == nil {
		f.command = ""
	}
	return f.fail
}

// agentsWith wires fakes, answering the prompt with answer.
func agentsWith(answer string, fakes ...*fakeAgent) (Agents, *strings.Builder) {
	out := &strings.Builder{}
	list := make([]core.Installer, len(fakes))
	for i, f := range fakes {
		list[i] = f
	}
	return Agents{
		Installers: list, Executable: "this", In: strings.NewReader(answer), Out: out,
		LookPath: func(name string) (string, error) { return name, nil },
	}, out
}

func TestInstallAndUninstall(t *testing.T) {
	broken := errors.New("boom")
	tests := []struct {
		name      string
		uninstall bool
		args      []string
		answer    string
		first     fakeAgent
		want      [2]string
		output    string
		errText   string
	}{
		{name: "yes on the prompt", answer: "Yes\n", want: [2]string{"this", "this"}, output: "a: register this"},
		{name: "declined", answer: "n\n", want: [2]string{"", "this"}, errText: "--yes"},
		{name: "end of input", want: [2]string{"", "this"}, errText: "--yes"},
		{name: "flag skips the prompt", args: []string{"--yes"}, want: [2]string{"this", "this"}, output: "b: already registered"},
		{name: "replaces older", args: []string{"a", "--yes"}, first: fakeAgent{command: "old"}, want: [2]string{"this", "this"}, output: "replaces old"},
		{name: "unknown agent", args: []string{"nope"}, want: [2]string{"", "this"}, errText: "valid names: a, b, c"},
		{name: "undetected agent", args: []string{"c"}, want: [2]string{"", "this"}, errText: "not found"},
		{name: "one failing", args: []string{"--yes"}, first: fakeAgent{fail: broken}, want: [2]string{"", "this"}, output: "a: failed: boom", errText: "failed for a"},
		{name: "uninstall", uninstall: true, args: []string{"--yes"}, want: [2]string{"", ""}, output: "binary is deleted"},
		{name: "uninstall declined", uninstall: true, answer: "no\n", want: [2]string{"", "this"}, errText: "--yes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := tt.first, &fakeAgent{name: "b", command: "this"}
			a.name = "a"
			agents, out := agentsWith(tt.answer, &a, b, &fakeAgent{name: "c", absent: true})
			run := agents.Install
			if tt.uninstall {
				run = agents.Uninstall
			}
			err := run(tt.args)
			if (err == nil) != (tt.errText == "") || (err != nil && !strings.Contains(err.Error(), tt.errText)) {
				t.Errorf("error = %v", err)
			}
			if got := [2]string{a.command, b.command}; got != tt.want {
				t.Errorf("commands = %q", got)
			}
			if !strings.Contains(out.String(), tt.output) {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

func TestDoctor(t *testing.T) {
	const model = `"models":[{"id":"p/m","min":"easy","max":"hard"}]`
	tests := []struct {
		name, config, command string
		noHarness             bool
		output, errText       string
	}{
		{name: "healthy", config: "{" + model + "}", command: "this", output: "a: registered\n"},
		{name: "other binary", config: "{" + model + "}", command: "old", output: "points to another binary: old"},
		{name: "not registered", config: "{" + model + "}", output: "install a", errText: "no agent is registered"},
		{name: "no harness", config: "{" + model + "}", command: "this", noHarness: true, output: "opencode.binary", errText: "harness is missing"},
		{name: "fake runner", config: `{"runner":"fake",` + model + "}", command: "this", noHarness: true, output: "not needed"},
		{name: "no model", config: "{}", command: "this", output: "models add", errText: "no model is configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			if err := os.WriteFile(e.config, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			agents, out := agentsWith("", &fakeAgent{name: "a", command: tt.command}, &fakeAgent{name: "c", absent: true})
			if tt.noHarness {
				agents.LookPath = func(string) (string, error) { return "", errors.New("missing") }
			}
			err := agents.Doctor([]string{"--config", e.config, "--state-dir", e.state})
			if (err == nil) != (tt.errText == "") || (err != nil && !strings.Contains(err.Error(), tt.errText)) {
				t.Errorf("error = %v", err)
			}
			if !strings.Contains(out.String(), tt.output) || !strings.Contains(out.String(), "c: not found") {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}
