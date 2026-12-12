# 0005. Blue Slip runs on macOS for now, with Linux left open

- Status: Accepted
- Date: 2026-12-12

## Context

Two of Blue Slip's jobs depend on the operating system. It has to find out who is asking: the app, the folder, and
whether the request comes from the user's own terminal. It also has to show a notice. The maintainer works on a Mac.
AI agents also run on Linux machines, often with the key agent forwarded from a Mac, where a notice shown on the
Linux machine would reach nobody.

## Decision

macOS is the only supported platform for now. The code keeps building on Linux, which CI checks, so Linux support can
be added later.

## Options considered

- **macOS now, Linux later**: matches the maintainer's use, and keeps the door to Linux open cheaply.
- **macOS only, for good**: drops the Linux build check, but would make Linux harder to add later.
- **macOS and Linux now**: wider reach, but Linux needs its own process lookup and notices, and an answer for
  forwarded key agents, where the notice belongs on the Mac rather than the Linux machine.

## Consequences

- Blue Slip isn't supported on Linux yet.
- Windows isn't considered.

## Cost if wrong

Low: Linux support is additive, and dropping it means removing one CI step.
