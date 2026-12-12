# 0009. Blue Slip is installed from source with go install, for now

- Status: Accepted
- Date: 2026-12-12

## Context

Blue Slip is two programs: `blueslip` and, on macOS, the notifier. The people likely to install it already run AI
coding agents, so they are developers. Programs downloaded by a browser on macOS are blocked by Gatekeeper unless
they are signed and notarised, which needs a paid Apple developer account.

## Decision

For now, Blue Slip is installed from source with `go install`, which builds both programs, and `blueslip install`
then sets it up. The README gives the exact command, pinned to a version. Other ways to install it can be added later
without changing this one.

## Options considered

- **`go install` from source**: nothing to host or sign, every tagged version can be installed at once, and programs
  built locally aren't blocked by Gatekeeper. Needs Go.
- **A Homebrew tap**: one familiar command, and Homebrew fetches Go itself to build. Gatekeeper doesn't apply, and the
  notifier app is built locally either way. But it's a tap to maintain, and Blue Slip's links would first have to
  point at Homebrew's stable path rather than its versioned one, or the first upgrade would leave them dangling.
- **Signed release downloads**: no Go needed, but they need an Apple developer account for signing and notarising,
  and a release pipeline.

## Consequences

- Installing needs Go and, on macOS, Apple's command-line developer tools for the notifier.
- There is no release pipeline to maintain: tagging a version is the release.
- Upgrading is the same `go install` with a newer version.

## Cost if wrong

Low: other ways to install can be added alongside at any time.
