# ADR 0018: Usage in each provider's billing terms

## Status

Accepted.

## Context

The ledger counts tokens and the dollars the harness reports. On a prepaid credit plan the harness reports 0 dollars, so an agent asked "what did this cost?" answered "nothing" while the plan was 33% used in an afternoon: credits per token differ by model (the cheap model costs a third of the strong one) and cached tokens cost almost nothing. The missing piece was not the agent's instructions alone: Aurora had no way to say how a provider is billed.

## Decision

- `plans` in the configuration (and the `set_plan` tool) declare per provider a kind: `credits` with a budget, a renew day and credit rates per model id, or `subscription`. Nothing is built in; the rates come from the provider's documentation through the user or the agent.
- `get_usage` adds a plain-language `summary` and structured `plans`: estimated credits and percent of the current period per plan and per model, subscription windows from the account caps, money for pay-per-token models, and what Aurora cannot see.
- The server instructions tell agents to relay that summary and to ask for plan details of providers without a plan entry.
- Figures are estimates from tokens Aurora ran: a task's tokens are recorded when it ends, other tools using the same key are invisible, and off-peak discounts are not applied. The provider console stays the source of truth, and the summary says so.

- An optional `max_percent` on a credit plan is a hard cap: when the estimate reaches it, the provider's models are `capped` and never used, even when forced (same mechanism as account caps). The check is cached for 30 seconds and fails open if the ledger cannot be read, since the estimate is a guard rail and not the account balance.

## Consequences

Questions about cost get an answer in the unit that actually runs out. Providers without a plan still show tokens and any reported dollars, labelled as unpriced.
