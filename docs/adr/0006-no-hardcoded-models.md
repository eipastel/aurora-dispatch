# ADR-0006: No hardcoded model catalog

Date: 2026-12-19. Status: accepted.

## Context

The default configuration shipped with two hardcoded Z.AI models, which
made the server appear broken for anyone without those models and coupled
the default build to a specific account.

## Decision

- The model catalog comes only from the operator's configuration
  (`config.json`), managed with `aurora-dispatch models add|remove|list`.
- With no models configured the server still starts and serves: `list_models`
  returns an empty list, and `submit_task` fails with the new stable error
  code `no_models_configured`, whose message tells the caller to configure a
  model.
- Default configuration values (retention, poll intervals) remain in code;
  only the model list is operator-owned.

## Consequences

- Fresh installs start with zero models and are configured in one command
  per model.
- The `default_agent`/model wiring of the harness is unaffected: models are
  passed explicitly per task.
