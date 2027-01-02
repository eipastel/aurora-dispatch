# ADR-0034: Automatic updates

Date: 2026-12-31. Status: accepted, changed by [ADR-0036](0036-immediate-updates.md): checks run every 5 minutes and at every start.

## Context

Updating meant running the install script by hand, so machines kept old versions. A server cannot restart itself: its agent session owns the process and its tasks.

## Decision

- While it runs, a server checks for a new release at most every 6 hours for all processes of a state directory together, and installs it over its own binary. Open sessions keep their version and `update_notice` tells them to open a new one.
- `aurora-dispatch update` does the same at once. `"auto_update": false` in the configuration turns the automatic check off.
- Only a newer `X.Y.Z` release is installed: no pre-releases and no way back. A binary built from source is left alone.
- The archive must match `checksums.txt`, and the new binary must start and report the expected version before it replaces the old one. A failure is logged, leaves the installed version in place and is not tried again until the next interval.
- The latest version comes from the redirect of the releases page, which has no request quota, unlike the API. The request carries nothing about the user.
- Windows cannot overwrite a running binary, so it is renamed to `*.old` first, as `install.ps1` does. Later updates delete the copies nobody runs.

## Consequences

- The checksum is published with the archive, so it proves an intact download, not its author. Whoever can publish a release can run code on every machine that updates itself. The install scripts trust the same source.
- Servers of two versions share one state directory more often. A release must keep the database and the configuration usable by the version before it.
- opencode and the MCP registrations are not updated. A release that needs either still says so in the changelog.
