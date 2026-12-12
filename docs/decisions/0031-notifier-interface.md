# 0031. Each notifier is a complete implementation of one interface, with no fallback between them

- Status: Accepted, not yet implemented
- Date: 2026-12-13

## Context

Blue Slip has three ways of showing notices today: BlueSlip.app, osascript, and none. Posting and testing go through
one interface (`Post`, `Test`), but the rest doesn't:

- the code that picks a notifier switches on the config value and looks for the app's file itself;
- `blueslip install` builds the app directly;
- `blueslip doctor` checks the operating system and the app's path, and checks for the app's type to choose its fix
  advice.

The config value `macos` also means two notifiers at once: the app, or osascript when the app is missing. So the owner
can't tell from the config which one is showing notices, and a missing app goes unnoticed: notices still appear, but as
Script Editor's banners that vanish.

## Decision

A notifier is everything about one way of showing notices, behind one interface:

- posting a notice;
- testing that notices get through, with its own advice when they don't;
- saying what setup it needs, and doing it when `blueslip install` asks;
- its own checks for `blueslip doctor`.

Each notifier stands alone, and there's no fallback between them. The config names exactly one: `app` (the default on
macOS), `osascript`, or `none`. If the chosen notifier can't post, the request gets a warning and `blueslip doctor`
reports it; Blue Slip doesn't switch to another notifier. Install, doctor and the request path know only the interface.

## Options considered

- **Separate notifiers, one named in the config**: what the config says is what shows notices, and a broken notifier is
  reported instead of hidden.
- **The app, falling back to osascript**: what the code does today. Notices keep coming when the app is missing, but in
  a worse form, and nothing says why.
- **The interface for posting only, with setup and checks done by install and doctor**: simpler while there's one real
  notifier, but each new one touches shared code.

## Consequences

- When the app is missing, there are no notices until `blueslip install` runs again, and the owner, approving only
  after a notice, refuses the prompts. That's louder than a fallback, and it's meant to be.
- `notifier = "macos"` stops being valid. An invalid config fails closed (0023), so a config that still says `macos`
  makes enforce mode refuse everything until it's changed. The README's config example changes with it.
- This is the notifier part of 0006. With this record, 0006 has one less thing to move.
- Tests can use a fake notifier for install and doctor as well as for posting.

## Cost if wrong

Low: it changes how the code is arranged and adds two config values.
