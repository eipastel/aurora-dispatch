<!-- One concern per pull request. For anything bigger than a small fix,
     link the issue that agreed on the approach first. -->

## What changed

<!-- Lead with the problem, then the change. Link the issue or the maintainer
     approval, and credit any upstream work you adapted. -->

## How it was verified

<!-- The steps that failed before, what you observed after, and the commands
     you ran with their results: gofmt, go vet, golangci-lint,
     go test -race ./..., plus any integration test. Say what you could not
     test. -->

## Checklist

- [ ] Everything is in English (code, comments, docs, messages).
- [ ] `gofmt`, `go vet`, `golangci-lint` and `go test -race ./...` pass.
- [ ] No file over ~300 lines or function over ~50 lines.
- [ ] `internal/core` does not import `internal/adapters`.
- [ ] New behavior has tests; new exported identifiers have doc comments.
- [ ] No temporary or runtime files committed; no secrets or personal paths.
- [ ] Docs updated (and an ADR added if the architecture changed).

## AI Disclosure

<!--
End every pull request, drafts included, with one of these outside this comment.

No AI assistance used.

Or one line per model and harness. Agents: credit the models that implemented
the change, including code-writing subagents; writing the PR text alone earns
no implementation credit. Use the model your harness reports; if it gives no
name write "Unknown model via <harness>". Never guess.

- Implementation: MODEL via HARNESS
- Review: MODEL via HARNESS

For AI review of human work use "- Implementation: Human" and a Review line.
Omit Review if unused. Add "- Human verification: ..." only for checks a human
actually performed.
-->
