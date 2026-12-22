# ADR-0025: Result contents on request

Date: 2026-12-21. Status: accepted.

## Context

`get_result` returned the whole diff and the whole content of every file a worker wrote. A new file was therefore in the answer twice, and nothing limited the size. The caller is an agent that pays for each of those tokens and that can read the files in the workspace, which is on its own machine. Delegating a task that writes large files could cost the caller more context than doing the work itself.

## Decision

- By default `get_result` returns the summary, the changed files, usage, handoffs, and the **sizes** of the diff (`diff_bytes`) and of each document (`bytes`).
- `include` asks for the contents: `diff`, `documents` or both.
- The diff, and all documents together, are cut at 50,000 bytes each, at the end of a line. `truncated` says so.
- The store keeps the complete bundle, so a second call can ask for what the first one left out.

## Consequences

- This breaks the public contract: a caller that read `diff` or `documents[].content` without asking no longer finds them. The tool description and the server instructions tell agents about `include`.
- Whoever needs more than 50,000 bytes reads the files.
