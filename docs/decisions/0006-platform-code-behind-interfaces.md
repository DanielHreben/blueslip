# 0006. Platform-specific code lives behind interfaces, one implementation per platform

- Status: Accepted, not yet implemented
- Date: 2026-12-12

## Context

Some of what Blue Slip does differs by operating system: finding out who is asking, showing notices, where its files
live, where a key agent's socket is by default, and parts of setup. Blue Slip runs on macOS now and may run on Linux
later (0005). Process lookup and notices are already interfaces, but other platform differences are handled by
checking the operating system inline.

## Decision

Everything that differs by operating system sits behind an interface, with one implementation per platform chosen at
build time. The rest of the code doesn't check which operating system it runs on. Today only macOS has
implementations; other platforms get placeholders that report "not supported".

## Options considered

- **Interfaces, one implementation per platform**: adding a platform means adding files, not editing shared code, and
  the shared code reads the same everywhere.
- **Operating-system checks where needed**: fewer files, but platform differences spread through the code, and adding
  a platform means finding every check.

## Consequences

- What still checks the operating system inline moves behind the platform's implementation: the default paths for
  config, data and log; setup's check for, and building of, the notifier app; the advice for fixing notifications;
  the default notifier; and the key agent's default socket path.
- A Linux port is a set of new files.
- Tests can swap in fakes for everything platform-specific.

## Cost if wrong

Low: it changes only how the code is arranged. Users see no difference.
