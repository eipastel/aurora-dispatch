# ADR-0005: Difficulty estimation heuristic

Date: 2026-12-19. Status: accepted, amended by [ADR-0022](0022-shared-model-limits-and-remote-cancel.md): the supervisor's hint is the estimate, listed steps count, and models that mostly failed lately come last. Since 2026-12-26 an estimate without a hint is `medium` at least: the keywords are English, and 63 recorded tasks counted as `trivial` because their short text only pointed at a file with a large task.

## Context

The router estimates how hard a task is (`docs/architecture.md`). Calling a
model to estimate would spend the very quota aurora-dispatch is trying to
save, and would make routing depend on a provider being up.

## Decision

`core/routing.HeuristicEstimator` estimates difficulty deterministically
from the submit request, without any model call:

- instruction length (0–6 points),
- keyword signals: design/migration/refactor/security/performance vocabulary
  (exploration), sequencing words (multi-step), domain vocabulary such as
  database/parser/protocol (domain), review/test/bug/race vocabulary
  (verification),
- one point per requested output kind and deliverable,
- the supervisor's hint moves the estimate at most one level, and only when
  the gap is two levels or more (a hint is a hint, not an order).

The score maps to the five documented difficulties with fixed thresholds.

**Model selection** (`core/routing.Select`): a forced model always wins. If
unforced, the first configured model (config order is the preference order,
cheapest first) whose difficulty range covers the estimate is chosen; when
no range covers it the model with the nearest range runs it: the strongest
for a task above every range, the easiest for one below. Models already tried in this task are
excluded, so a handoff never repeats the model that just hit its limit.

## Consequences

- Routing is testable without network and never blocks a task.
- The heuristic is deliberately conservative; an estimator that calls a
  model can be added later behind the same `Estimator` interface.
