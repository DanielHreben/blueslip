# 0031. Each notifier is a complete implementation of one interface

- Status: Accepted, not yet implemented
- Date: 2026-12-12

## Context

Blue Slip has three notifiers today: BlueSlip.app, osascript, and none. Posting and testing go through one interface
(`Post`, `Test`), but the rest doesn't:

- the code that picks a notifier switches on the config value and looks for the app's file itself;
- `blueslip install` builds the app directly;
- `blueslip doctor` checks the operating system and the app's path, and checks for the app's type to choose its fix
  advice.

So a new notifier, such as one for Linux or one that reaches a phone, would mean editing install, doctor and the
request path.

## Decision

A notifier is everything about one way of showing notices, behind one interface:

- posting a notice;
- testing that notices get through, with its own advice when they don't;
- saying what setup it needs, and doing it when `blueslip install` asks;
- its own checks for `blueslip doctor`.

Notifiers are chosen by name from the config through a list of the ones available on the platform. A fallback, such as
the app falling back to osascript, is itself a notifier that wraps two others. Install, doctor and the request path
know only the interface.

## Options considered

- **One interface for everything a notifier does**: a new notifier is a new file. Install and doctor don't change.
- **The interface for posting only, with setup and checks done by install and doctor**: what the code does today. It's
  simpler while there's one real notifier, but each new one touches shared code.

## Consequences

- The config values stay as they are: `macos` (the app, falling back to osascript) and `none`.
- This is the notifier part of 0006. With this record, 0006 has one less thing to move.
- Tests can use a fake notifier for install and doctor as well as for posting.

## Cost if wrong

Low: it changes only how the code is arranged. Users see no difference.
