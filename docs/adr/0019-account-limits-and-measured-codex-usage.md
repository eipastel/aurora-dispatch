# 0019. Account limits and measured Codex usage

Status: accepted

## Context

A task failed in 13 seconds on `openai/gpt-6-sol` although the account had a 75% cap. The ChatGPT plan was out of usage, and Aurora could not know: the `codex` cap read the rate limit snapshot the Codex CLI writes into its session log, and that file only changes when the Codex CLI runs. Usage made through opencode workers or the ChatGPT app never reached it, so the guard saw an old, low number. The real error was `provider.chatgpt-limit` ("subscription sharing usage limit") with HTTP status 200.

Also, a limit of one model rested only that model. A ChatGPT or Claude plan is shared by all its models, so the next attempt failed on the sibling model for the same reason.

## Decision

- `CodexProbeSource` measures the usage: it runs one tiny `codex exec` request (read-only, from an empty temp directory) at most every 30 minutes, then reads the snapshot the CLI wrote. If the CLI answers that the usage limit was hit, the reading is 100%. The login file is never opened. If neither an answer nor a snapshot exists the account stays blocked, as before.
- Runners mark an `AccountLimit` on an outcome when the limit belongs to the whole account (`provider.chatgpt-limit`, subscription sharing messages, every Claude Code limit). The engine then rests every model of that provider for `account_limit_cooldown_minutes` (default 60), not only the model that ran. A free-tier limit stays per model.

## Consequences

- A probe costs a few thousand tokens of the ChatGPT plan and leaves one small session file in the Codex sessions folder.
- The cap is measured, not guaranteed: usage between two probes is unseen, and an account limit that is hit anyway now rests the whole provider instead of one model.
- Provider-specific reset times (the Codex CLI prints "try again at 7:25 PM") are not parsed; the cooldown is fixed.
