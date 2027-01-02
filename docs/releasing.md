# Releasing

A release is a git tag. Pushing a tag `vX.Y.Z` runs `.github/workflows/release.yml`, which builds the archives with GoReleaser and publishes the GitHub release. The release notes are the matching section of `CHANGELOG.md`.

## Versioning

[Semantic Versioning](https://semver.org/): every release is a patch (`z`) by default, whatever it contains. **Only the maintainer decides to raise the minor (`y`) or major (`x`) version**: an agent may suggest it but never does it without that decision. A patch that changes how something behaves says so at the top of its changelog section. Config files and the SQLite state stay compatible across updates: new config fields are optional and the database has versioned migrations. Installed servers update themselves within minutes ([ADR-0036](adr/0036-immediate-updates.md)), often while sessions of the version before are open, so that version must keep working with the new state too.

## Steps

1. **Merge everything** that belongs in the release into `main` through pull requests. CI must be green.
2. **Update `CHANGELOG.md` in a pull request** (title `chore: release vX.Y.Z`):
   - Rename the `## [Unreleased]` entries into a new `## [X.Y.Z] - YYYY-MM-DD` section, grouped under Added, Changed, Fixed, Removed or Security. Write for users: what they can do now, what changed for them, anything they must do to upgrade.
   - Leave an empty `## [Unreleased]` above it and update the links at the bottom.
3. **Check locally** (optional, the pull request runs the same dry run in CI):

   ```sh
   goreleaser release --snapshot --clean --skip=publish
   ```

4. **Tag the merge commit and push the tag:**

   ```sh
   git checkout main && git pull
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

5. **Watch the Release workflow.** It fails early if `CHANGELOG.md` has no section for the tag. When it passes, the release has six archives (Linux, macOS and Windows for amd64 and arm64) and `checksums.txt`.
6. **Smoke-test one archive:** download it, run `aurora-dispatch version`, and connect it to an MCP client.

A version with a suffix (`v0.2.0-rc.1`) is published as a pre-release automatically.

## If a release is wrong

Do not move a published tag. Fix forward with the next patch version. A release that must disappear can be deleted on GitHub, then delete its tag (`git push origin :refs/tags/vX.Y.Z`) before reusing the number.

## The install scripts

`install.ps1` and `install.sh` at the repository root always install the latest published release, so they need no change per release. They, and the updater in `internal/adapters/selfupdate`, depend on the archive names `aurora-dispatch_<version>_<os>_<arch>` and on `checksums.txt` from `.goreleaser.yaml`: change those only together. Test a change by installing into a temporary folder with `AURORA_INSTALL_DIR` and `AURORA_SKIP_SETUP=1`.

## The install domain

The public commands use `thyagopastel.com/mcp/<repo>/install.ps1|sh`. They are Cloudflare redirect rules (zone `thyagopastel.com`, Rules, Redirect Rules, 302), not copies: `/mcp/<repo>/install.<ext>` goes to the script on the repository's `main`, and `/mcp/<repo>/<ref>/install.<ext>` to the script at a tag or branch. The pinned rules come first because the wildcards would otherwise swallow the ref. A new MCP repository works without touching the domain as long as it has `install.ps1` and `install.sh` in its root. The scripts themselves live only in the repositories.

## What the build does

GoReleaser (`.goreleaser.yaml`) compiles `cmd/aurora-dispatch` with `CGO_ENABLED=0` (the SQLite driver is pure Go), stamps the version into the binary (`-X main.version`), and packs each build with `LICENSE`, `README.md` and `CHANGELOG.md` (zip on Windows, tar.gz elsewhere).
