# 0042. Blue Slip is also offered through a Homebrew tap, with links that survive upgrades

- Status: Accepted, not yet implemented
- Date: 2026-12-15

## Context

`go install` needs Go and is unfamiliar to many Mac users (0009). Homebrew is how most of them install command-line
tools. But Homebrew keeps each version in its own folder, `Cellar/blueslip/<version>/`, and links it from a stable path
such as `/opt/homebrew/bin/blueslip`. Blue Slip links to its binary's real path today, so under Homebrew its links
would point into one version's folder and break when that version is removed.

## Decision

- The formula lives in this repository, at `Formula/blueslip.rb`, and builds both programs from the tagged source.
  Owners install with `brew tap DanielHreben/blueslip https://github.com/DanielHreben/blueslip`, then
  `brew install blueslip`. Homebrew fetches Go for the build, and the notifier needs Apple's command-line tools, which
  Homebrew requires anyway.
- `blueslip install` links to the `blueslip` the owner ran, such as `/opt/homebrew/bin/blueslip`, when that path leads
  to the same binary, instead of to the binary's real path. When Blue Slip runs, it still resolves its real path, as it
  must for ssh's LocalCommand.
- The formula's notes say to run `blueslip install` after installing and after each upgrade, to rebuild the notifier
  app (0028).
- `go install` stays as it is (0009).

## Options considered

- **A formula in this repository, building from source**: one repository to maintain, no signing, and full control
  over the formula.
- **A separate `homebrew-tap` repository**: a one-command install, but a second repository to keep in step.
- **Homebrew's main repository**: no tap to add, but it accepts only tools that are already well known, and every
  change goes through its review.
- **Prebuilt bottles**: faster installs with no Go, but they need a build pipeline for each macOS version.
- **Link to the real path, as today**: no change, but every upgrade breaks the links.

## Consequences

- Each release is a tag followed by a commit updating the formula's version and checksum, since the checksum exists
  only after the tag.
- Tapping clones the whole repository, which is small.
- doctor's link checks must accept links to the stable path (0038).
- If the owner ran blueslip by its real path, install links there, and an upgrade can still break the links. doctor
  then reports them and says to run install again.

## Cost if wrong

Low: a formula and a change to which path install links to.
