// Usage and history subcommands print reports from the local state
// directory: the usage ledger (aggregated by model and by day) and the task
// history.
package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/eipastel/aurora-dispatch/internal/adapters/history"
	"github.com/eipastel/aurora-dispatch/internal/adapters/store/sqlite"
)

// Usage prints the aggregated usage ledger.
func Usage(args []string) error {
	ctx, scanner, _, err := resolve(args)
	if err != nil {
		return err
	}
	from, err := parseTime(scanner.value("since", ""))
	if err != nil {
		return err
	}
	to, err := parseTime(scanner.value("until", ""))
	if err != nil {
		return err
	}
	model := scanner.value("model", "")
	store, err := sqlite.Open(ctx.Layout.DatabaseFile())
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	totals, err := store.UsageTotals(context.Background(), from, to, model)
	if err != nil {
		return err
	}
	if model != "" {
		fmt.Fprintf(ctx.Stdout, "model filter: %s\n", model)
	}
	if len(totals.ByModel) == 0 {
		fmt.Fprintln(ctx.Stdout, "no usage recorded")
		return nil
	}
	for _, u := range totals.ByModel {
		fmt.Fprintf(ctx.Stdout, "%s\tin=%d out=%d reasoning=%d cache_r=%d cache_w=%d steps=%d cost=%.6f USD dur=%.1fs\n",
			u.Model, u.InputTokens, u.OutputTokens, u.ReasoningTokens,
			u.CacheReadTokens, u.CacheWriteTokens, u.Steps, u.CostUSD, u.DurationSeconds)
	}
	for _, day := range totals.ByDay {
		fmt.Fprintf(ctx.Stdout, "%s\tin=%d out=%d reasoning=%d cost=%.6f USD steps=%d\n",
			day.Date, day.Usage.InputTokens, day.Usage.OutputTokens,
			day.Usage.ReasoningTokens, day.Usage.CostUSD, day.Usage.Steps)
	}
	return nil
}

// History prints the last N task history entries.
func History(args []string) error {
	ctx, scanner, _, err := resolve(args)
	if err != nil {
		return err
	}
	n, err := scanner.intValue("last", 10)
	if err != nil {
		return err
	}
	entries, err := history.ReadLast(ctx.Layout.HistoryDir(), n)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(ctx.Stdout, "no task history yet")
		return nil
	}
	for _, e := range entries {
		fmt.Fprintf(ctx.Stdout, "%s\t%s\t%s\t%s\ttokens=%d cost=%.6f USD files=%d handoffs=%d\t%s\n",
			e.UpdatedAt.Local().Format("2006-01-02 15:04"), e.TaskID, e.State, e.Models,
			e.Tokens, e.CostUSD, e.Changed, e.Handoffs, e.Summary)
	}
	return nil
}

// parseTime parses an optional RFC3339 timestamp.
func parseTime(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("--since/--until must be RFC3339 timestamps: %w", err)
	}
	return &parsed, nil
}
