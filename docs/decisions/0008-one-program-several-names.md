# 0008. Blue Slip is one program that acts by the name it's called under

- Status: Accepted
- Date: 2026-12-12

## Context

Blue Slip stands in for several programs (0002): `ssh`, git's signing program, and any other program it wraps. It also
has its own commands, for lodging a slip, checking the setup and reading the log. Each stand-in has to be a file with
the right name: the one on `PATH` has to be called `ssh`, and git needs a program to run for signing.

## Decision

Blue Slip is one program, `blueslip`. Links to it named after the programs it wraps, such as `ssh`, and
`blueslip-sign` for git's signing, make it act as that wrapper. Called as `blueslip`, it runs its own commands.

## Options considered

- **One program, several names**: one file to install and upgrade, and the wrappers and commands can never be
  different versions.
- **A separate program per wrapper**: each one smaller, but several to install and keep at the same version, with the
  shared code built into each anyway.
- **One program, subcommands only** (`blueslip ssh …`): no naming trick, but the stand-in for `ssh` on `PATH` must
  still be a file called `ssh`, so it would need links or small scripts anyway.

## Consequences

- Setup creates the links, and its checks confirm each one points at Blue Slip under the right name.
- Upgrading Blue Slip upgrades every wrapper at once.
- A link's name decides what Blue Slip does, so a link with the wrong name does the wrong job.
- The macOS notifier is a separate program, because macOS shows notifications only from an app. That choice belongs
  with how notices are shown.

## Cost if wrong

Low: splitting into several programs later would change only the entry points and setup.
