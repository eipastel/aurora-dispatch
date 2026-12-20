---
name: file-pr
description: "Draft, open or update an aurora-dispatch pull request following the contribution rules, observed evidence and AI disclosure."
---

# File an aurora-dispatch PR

1. Read `CONTRIBUTING.md`, `AGENTS.md` and `.github/PULL_REQUEST_TEMPLATE.md`. Check the real base, head, existing pull requests and the complete diff. One problem per pull request; a new feature needs prior agreement with the maintainer, linked in the body.
2. Run `gofmt -l .`, `go vet ./...`, `golangci-lint run` and `go test -race ./...`. Keep the real results for the body.
3. Write a short title describing the effect. In **What changed** lead with the problem, link the issue or approval, and credit upstream work.
4. In **How it was verified** give the commands and their observed results, and what remains untested. Do not report a check you did not run.
5. End the body with the disclosure, with real names and no guesses:

```markdown
## AI Disclosure

- Implementation: MODEL via HARNESS
- Review: MODEL via HARNESS
```

   One line per implementing model, including code-writing subagents. Writing the pull request text alone earns no implementation credit. Use `Unknown model via HARNESS` when the harness hides the model. For work with no AI use `No AI assistance used.`
6. Check text and attachments for secrets and private paths, then open it with `gh pr create --assignee @me`.
7. Do not merge it. A human reviews and merges.
