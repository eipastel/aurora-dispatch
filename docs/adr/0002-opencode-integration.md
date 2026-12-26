# ADR-0002: Driving opencode non-interactively with our own instructions

Date: 2026-12-19. Status: accepted; the instructions are now added to the harness's prompt instead of replacing it ([ADR-0030](0030-worker-rules-on-top-of-the-harness-prompt.md)). Verified against **opencode v2.6.4** on
Windows (`opencode --version`), not against documentation alone.

## Context

Workers run in an opencode-based harness driven by our own prompts and rules,
replacing the harness's built-in instructions and guardrails
(`docs/vision.md`, idea 6). The runner adapter must start opencode without a
terminal, choose the model, keep the workspace clean and detect quota
exhaustion.

## Findings, each verified by running the tool

1. **Non-interactive run.** `opencode run [message]` executes one prompt and
   exits. Useful flags: `--model <provider>/<model>`, `--agent <id>`,
   `--auto` (auto-approve permissions not explicitly denied), `--format
   json` (NDJSON event stream), `--standalone` (private server instead of
   the shared background service), `--title`, `--archived`. Exit code 0 on
   success, 1 on failure.
2. **Structured output.** `--format json` emits one JSON object per line:
   `step_start`, `retry` (with `error.type`, for example
   `provider.rate-limit`, `status: 429`), `text` (the assistant message
   parts, the last one is the final answer), and `step_finish` (with
   `tokens: {input, output, reasoning, cache{read,write}}`). Events carry
   the `sessionID`. This is how the runner extracts the summary, usage and
   limit signals.
3. **Replacing the default instructions.** A custom agent with a `system`
   field *replaces the provider's base prompt*. Agents load from
   configuration **files**, and — verified empirically — only a **direct
   `opencode.json` in the working directory** applies the agent's `system`
   prompt. A `.opencode/opencode.json` or the environment variables
   `OPENCODE_CONFIG`/`OPENCODE_CONFIG_CONTENT` register the agent name (an
   unknown `--agent` fails with `Agent not found`) but **drop its `system`
   prompt**: with them the request bytes match the default-prompt runs
   (verified by prompt-cache statistics: `cache.read` stayed at ~12.5k
   tokens, and the reply ignored a mandatory marker that the file-based
   config produces). Therefore the runner writes a per-run
   `opencode.json` **at the workspace root**, backing up and restoring any
   existing file, and parking any `.opencode/opencode.json` for the
   duration of the run (it would override the direct file).
4. **Ambient instruction leakage.** opencode imports the user's global
   Claude Code prompt; a test agent received personal rules from
   `~/.claude/CLAUDE.md` (reply in Brazilian Portuguese, address the user as
   "mestre") even in a clean directory. `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1`
   disables that import; with it the same agent answered in English without
   the imported rules. The runner always sets it. Ancestor
   `AGENTS.md`/`CLAUDE.md` files in the workspace tree are still loaded, so
   our system prompt is worded as a mandatory override.
5. **Model selection.** `opencode models` lists model ids as
   `provider/model`; the free Z.AI model is `zai/glm-4.7-flash`. The runner
   always passes `--model` explicitly: the background service may otherwise
   run a different model than the project config suggests.
6. **Clean workspace.** opencode itself creates no files in the working
   directory (verified: only files the run created appeared; sessions and
   logs live under `~/.local/share/opencode`).
7. **Failure surfaces.** On unrecoverable API errors opencode prints
   `Error: <message>` to stderr and exits 1. Rate limiting appears as retry
   lines (`retrying (attempt N): Rate limit reached for requests` /
   `The service may be temporarily overloaded, please try again later`, Z.AI
   code 1305, HTTP 429) before either succeeding or giving up.
8. **The prompt must go over stdin.** `opencode run` takes the message as
   argv, but opencode.exe (a Bun binary) truncates a multiline argv element
   at the first newline: a worker received only the first line of its
   instructions (reproduced twice, with the model asking for the missing
   task). The same prompt piped through stdin arrives complete (verified:
   multi-line arithmetic prompt answered correctly). The runner therefore
   writes the prompt to the process stdin and closes it.

## Decision

The runner adapter (`internal/adapters/runner/opencode`) starts
`opencode run --standalone --agent aurora --model <id> --auto --format json
<prompt>` with cwd = workspace, env `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1`
plus the `AURORA_*` variables, having written the per-run agent config into
the workspace. It parses the NDJSON stream for the final text, token usage
and limit events, and classifies the exit.

## Consequences

- The workspace briefly contains `opencode.json` during a run; the runner
  restores/removes it on every exit path and the engine's before/after
  comparison would flag it otherwise.
- Limit detection is text-based (see ADR-0003); providers that fail
  differently degrade to `failed`, never to a false handoff.
- `--standalone` avoids stale configuration cached by the shared background
  service.
