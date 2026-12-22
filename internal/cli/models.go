// Subcommand models manages the configured model catalog: it lists what the
// harness can reach, adds and removes models with validation, and tests a
// model with a trivial prompt.
package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	opencode "github.com/eipastel/aurora-dispatch/internal/adapters/runner/opencode"
	"github.com/eipastel/aurora-dispatch/internal/core"
	"github.com/eipastel/aurora-dispatch/internal/core/task"
	"github.com/eipastel/aurora-dispatch/internal/platform"
)

// Models dispatches the models subcommands.
func Models(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: aurora-dispatch models available|add|remove|list|test")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "available":
		return modelsAvailable(rest)
	case "add":
		return modelsAdd(rest)
	case "remove":
		return modelsRemove(rest)
	case "list":
		return modelsList(rest)
	case "test":
		return modelsTest(rest)
	default:
		return fmt.Errorf("unknown models command %q", sub)
	}
}

// modelsAvailable prints every model id the harness can reach.
func modelsAvailable(args []string) error {
	ctx, _, _, err := resolve(args)
	if err != nil {
		return err
	}
	ids, err := availableModels(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		fmt.Fprintln(ctx.Stdout, id)
	}
	return nil
}

// availableModels runs the harness listing through the opencode adapter.
func availableModels(ctx Context) ([]string, error) {
	return opencode.AvailableModels(context.Background(), ctx.Config.OpenCode.Binary)
}

// modelsAdd validates a model and saves it to the configuration.
func modelsAdd(args []string) error {
	ctx, scanner, rest, err := resolve(args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return fmt.Errorf("usage: aurora-dispatch models add <provider/model> --min <difficulty> --max <difficulty> [--manual]")
	}
	id := rest[0]
	min := scanner.value("min", "")
	max := scanner.value("max", "")
	maxConcurrent, err := scanner.intValue("max-concurrent", 0)
	if err != nil {
		return err
	}
	if min == "" || max == "" {
		return fmt.Errorf("--min and --max are required difficulty bounds")
	}
	if _, err := task.ParseDifficulty(min); err != nil {
		return err
	}
	if _, err := task.ParseDifficulty(max); err != nil {
		return err
	}
	available, err := availableModels(ctx)
	if err != nil {
		return err
	}
	if err := opencode.ValidateModelID(available, id); err != nil {
		return err
	}
	added := platform.ModelFile{ID: id, Min: min, Max: max, MaxConcurrent: maxConcurrent, Manual: scanner.saw["manual"]}
	_, err = platform.Update(ctx.ConfigPath, func(cfg *platform.File) error {
		if slices.ContainsFunc(cfg.Models, hasID(id)) {
			return fmt.Errorf("model %q is already configured; remove it first", id)
		}
		cfg.Models = append(cfg.Models, added)
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Stdout, "added %s (difficulty %s..%s)\n", id, min, max)
	return nil
}

// modelsRemove removes one configured model.
func modelsRemove(args []string) error {
	ctx, _, rest, err := resolve(args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return fmt.Errorf("usage: aurora-dispatch models remove <id>")
	}
	id := rest[0]
	_, err = platform.Update(ctx.ConfigPath, func(cfg *platform.File) error {
		if !slices.ContainsFunc(cfg.Models, hasID(id)) {
			return fmt.Errorf("model %q is not configured", id)
		}
		cfg.Models = slices.DeleteFunc(cfg.Models, hasID(id))
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Stdout, "removed %s\n", id)
	return nil
}

// hasID matches a configured model by id.
func hasID(id string) func(platform.ModelFile) bool {
	return func(m platform.ModelFile) bool { return m.ID == id }
}

// modelsList prints the configured models.
func modelsList(args []string) error {
	ctx, _, _, err := resolve(args)
	if err != nil {
		return err
	}
	if len(ctx.Config.Models) == 0 {
		fmt.Fprintln(ctx.Stdout, "no models configured; run aurora-dispatch models add")
		return nil
	}
	for _, m := range ctx.Config.Models {
		line := fmt.Sprintf("%s\tmin=%s max=%s", m.ID, m.Min, m.Max)
		if m.MaxConcurrent > 0 {
			line += fmt.Sprintf(" max-concurrent=%d", m.MaxConcurrent)
		}
		if m.Manual {
			line += " manual"
		}
		if m.Status != "" {
			line += fmt.Sprintf(" status=%s", m.Status)
		}
		fmt.Fprintln(ctx.Stdout, line)
	}
	return nil
}

// modelsTest sends a trivial prompt through the harness and reports the
// result.
func modelsTest(args []string) error {
	ctx, _, rest, err := resolve(args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return fmt.Errorf("usage: aurora-dispatch models test <id>")
	}
	id := rest[0]
	started := time.Now()
	outcome, err := runTest(ctx, id)
	if err != nil {
		return err
	}
	seconds := time.Since(started).Seconds()
	switch outcome.Status {
	case core.OutcomeCompleted:
		fmt.Fprintf(ctx.Stdout,
			"model %s: ok in %.1fs, %d input tokens, %d output tokens, %d reasoning tokens, %.6f USD, %d steps\n",
			id, seconds, outcome.Usage.InputTokens, outcome.Usage.OutputTokens,
			outcome.Usage.ReasoningTokens, outcome.Usage.CostUSD, outcome.Usage.Steps)
	case core.OutcomeLimitHit:
		return fmt.Errorf("model %s is rate limited: %s", id, outcome.Detail)
	default:
		return fmt.Errorf("model %s test failed: %s", id, outcome.Detail)
	}
	return nil
}

// runTest sends a trivial prompt through the real harness in a temporary
// workspace.
func runTest(ctx Context, id string) (core.Outcome, error) {
	tmp, err := os.MkdirTemp("", "aurora-model-test-*")
	if err != nil {
		return core.Outcome{}, fmt.Errorf("create temp workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	runner := opencode.New(opencode.Config{
		Binary: ctx.Config.OpenCode.Binary,
		Agent:  ctx.Config.OpenCode.Agent,
	}, nil)
	spec := core.RunnerSpec{
		TaskID:         "models-test",
		Model:          id,
		Workspace:      tmp,
		RunDir:         filepath.Join(tmp, ".run"),
		CheckpointPath: filepath.Join(tmp, ".run", "checkpoint.json"),
		Prompt:         "Reply with exactly: OK",
	}
	return runner.Run(context.Background(), spec)
}
