// Subcommands install and uninstall register the MCP server with the AI
// agents of this machine, after showing what will change.
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// Agents holds what the agent commands need, wired by the composition root.
type Agents struct {
	// Installers lists every supported agent.
	Installers []core.Installer
	// Executable is the command to register.
	Executable string
	// In answers the consent prompt.
	In io.Reader
	// Out receives the report.
	Out io.Writer
	// LookPath finds the worker harness.
	LookPath func(string) (string, error)
}

// change is one planned modification of an agent.
type change struct {
	name  string
	apply func(context.Context) error
}

// plan describes the change one agent needs, nil when none.
type plan func(ctx context.Context, in core.Installer, named bool) (*change, error)

// Install registers this binary with the named agents, or every detected one.
func (a Agents) Install(args []string) error {
	return a.run("install", "registered", args, a.planInstall)
}

// Uninstall removes the registration from the named agents, or every
// detected one that has it.
func (a Agents) Uninstall(args []string) error {
	err := a.run("uninstall", "removed", args, a.planUninstall)
	fmt.Fprintln(a.Out, "Neither ~/.aurora-dispatch nor the aurora-dispatch binary is deleted.")
	return err
}

// run selects the agents, shows the plan, asks for consent and applies it. A
// failing agent does not stop the others.
func (a Agents) run(verb, done string, args []string, describe plan) error {
	scanner, err := scanArgs(args)
	if err != nil {
		return err
	}
	chosen, err := a.selected(scanner.args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	var changes []change
	var failed []string
	for _, in := range chosen {
		c, err := describe(ctx, in, len(scanner.args) > 0)
		if err != nil {
			fmt.Fprintf(a.Out, "%s: %v\n", in.Name(), err)
			failed = append(failed, in.Name())
		} else if c != nil {
			changes = append(changes, *c)
		}
	}
	if len(changes) > 0 {
		if !scanner.saw["yes"] && !a.confirm() {
			return fmt.Errorf("nothing changed; answer y or pass --yes to %s", verb)
		}
		failed = append(failed, a.apply(ctx, done, changes)...)
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s failed for %s", verb, strings.Join(failed, ", "))
	}
	return nil
}

// apply runs the changes and returns the agents that failed.
func (a Agents) apply(ctx context.Context, done string, changes []change) []string {
	var failed []string
	for _, c := range changes {
		if err := c.apply(ctx); err != nil {
			fmt.Fprintf(a.Out, "%s: failed: %v\n", c.name, err)
			failed = append(failed, c.name)
			continue
		}
		fmt.Fprintf(a.Out, "%s: %s\n", c.name, done)
	}
	if len(failed) < len(changes) {
		fmt.Fprintln(a.Out, "Open a new session of each changed agent to apply it.")
	}
	return failed
}

// selected resolves the requested names; none means every detected agent.
func (a Agents) selected(names []string) ([]core.Installer, error) {
	byName := map[string]core.Installer{}
	valid := make([]string, 0, len(a.Installers))
	var chosen []core.Installer
	for _, in := range a.Installers {
		byName[in.Name()] = in
		valid = append(valid, in.Name())
		if len(names) == 0 && in.Detected() {
			chosen = append(chosen, in)
		}
	}
	for _, name := range names {
		in, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("unknown agent %q; valid names: %s", name, strings.Join(valid, ", "))
		}
		if !in.Detected() {
			return nil, fmt.Errorf("agent %s was not found on this machine", name)
		}
		if !slices.Contains(chosen, in) {
			chosen = append(chosen, in)
		}
	}
	if len(chosen) == 0 {
		return nil, errors.New("no supported agent found; supported: " + strings.Join(valid, ", "))
	}
	return chosen, nil
}

// planInstall registers unless this binary already is. An unreadable
// registration is replaced, since installing overwrites it.
func (a Agents) planInstall(ctx context.Context, in core.Installer, _ bool) (*change, error) {
	current, ok, err := in.Registered(ctx)
	note := ""
	switch {
	case err != nil:
		note = fmt.Sprintf(" (current registration unreadable: %v)", err)
	case ok && a.isThisBinary(current):
		fmt.Fprintf(a.Out, "%s: already registered\n", in.Name())
		return nil, nil
	case ok:
		note = fmt.Sprintf(" (replaces %s)", current)
	}
	fmt.Fprintf(a.Out, "%s: register %s%s\n", in.Name(), a.Executable, note)
	return &change{name: in.Name(), apply: func(ctx context.Context) error {
		return in.Install(ctx, a.Executable)
	}}, nil
}

// planUninstall removes an existing registration.
func (a Agents) planUninstall(ctx context.Context, in core.Installer, named bool) (*change, error) {
	current, ok, err := in.Registered(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the registration: %w", err)
	}
	if !ok {
		if named {
			fmt.Fprintf(a.Out, "%s: not registered\n", in.Name())
		}
		return nil, nil
	}
	fmt.Fprintf(a.Out, "%s: remove the registration of %s\n", in.Name(), current)
	return &change{name: in.Name(), apply: in.Uninstall}, nil
}

// confirm asks on In; only y or yes agrees.
func (a Agents) confirm() bool {
	fmt.Fprint(a.Out, "Proceed? [y/N] ")
	// A read error leaves the answer empty, which declines.
	answer, _ := bufio.NewReader(a.In).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// isThisBinary compares a registered command with the running executable.
func (a Agents) isThisBinary(command string) bool {
	x, y := filepath.Clean(command), filepath.Clean(a.Executable)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(x, y)
	}
	return x == y
}
