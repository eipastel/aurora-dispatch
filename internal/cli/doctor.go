// Subcommand doctor reports, without changing anything, what is missing for
// an agent to delegate tasks. Every problem line names its fix, since agents
// read it too.
package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/eipastel/aurora-dispatch/internal/core"
)

// Doctor checks the agents, the worker harness and the model catalog, and
// fails when delegation cannot work.
func (a Agents) Doctor(args []string) error {
	cfg, _, _, err := resolve(args)
	if err != nil {
		return err
	}
	var problems []string
	if a.reportAgents(context.Background()) == 0 {
		problems = append(problems, "no agent is registered")
	}
	binary := cfg.Config.OpenCode.Binary
	if binary == "" {
		binary = "opencode"
	}
	switch path, err := a.LookPath(binary); {
	case cfg.Config.Runner == "fake":
		fmt.Fprintln(a.Out, "harness: not needed, runner is fake")
	case err != nil:
		fmt.Fprintf(a.Out, "harness: %s not found; fix: install opencode (https://opencode.ai) or set opencode.binary in %s\n",
			binary, cfg.ConfigPath)
		problems = append(problems, "the worker harness is missing")
	default:
		fmt.Fprintf(a.Out, "harness: %s\n", path)
	}
	if n := len(cfg.Config.Models); n > 0 {
		fmt.Fprintf(a.Out, "models: %d configured\n", n)
	} else {
		fmt.Fprintln(a.Out, "models: none configured; fix: run `aurora-dispatch models available`, "+
			"then `aurora-dispatch models add <provider/model> --min <difficulty> --max <difficulty>`")
		problems = append(problems, "no model is configured")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// reportAgents prints one line per known agent and returns how many have a
// registration.
func (a Agents) reportAgents(ctx context.Context) int {
	registered := 0
	for _, in := range a.Installers {
		status, ok := a.agentStatus(ctx, in)
		fmt.Fprintf(a.Out, "%s: %s\n", in.Name(), status)
		if ok {
			registered++
		}
	}
	return registered
}

// agentStatus describes one agent and whether it has a registration.
func (a Agents) agentStatus(ctx context.Context, in core.Installer) (string, bool) {
	if !in.Detected() {
		return "not found", false
	}
	fix := "; fix: run `aurora-dispatch install " + in.Name() + "`"
	current, ok, err := in.Registered(ctx)
	switch {
	case err != nil:
		return fmt.Sprintf("cannot read the registration: %v%s", err, fix), false
	case !ok:
		return "not registered" + fix, false
	case !a.isThisBinary(current):
		return "registered, points to another binary: " + current + fix, true
	}
	return "registered", true
}
