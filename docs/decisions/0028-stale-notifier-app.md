# 0028. doctor checks that the notifier app matches blueslip's version

- Status: Accepted, not yet implemented
- Date: 2026-12-12

## Context

BlueSlip.app holds its own copy of the notifier binary (0027). Upgrading blueslip replaces the installed binaries but
not that copy, so the app stays at the version it was built with until `blueslip install` runs again. If a later
version changes how blueslip talks to the app, an old app fails without a word: blueslip starts it and doesn't wait,
so no notice appears and nothing reports why. The owner, told to approve only when a notice came first, then sees
prompts with no notice.

## Decision

The app's `Info.plist` already records blueslip's version when it was built. `blueslip doctor` compares it with its
own version, and when they differ it fails the BlueSlip.app check with the fix "run 'blueslip install'". The README's
install section says to run `blueslip install` after every upgrade. blueslip doesn't rebuild the app by itself.

## Options considered

- **doctor compares versions, and the README says to reinstall**: no cost on the request path, and the fix is one
  command the owner already knows.
- **Rebuild automatically when the versions differ**: nothing to remember, but it runs codesign and the macOS app
  registry in the middle of someone's ssh or commit, and changes the owner's Mac without asking (install asks first).
- **Point the app at the installed binary instead of copying it**: never stale, but macOS won't sign a bundle whose
  main program is a link, and the notification permission belongs to the bundle.
- **Leave it**: simplest, and the failure stays silent.

## Consequences

- Until the owner runs doctor or install, a stale app can still go unnoticed.
- The check compares release numbers, so it can't tell builds between releases apart.
- Rebuilding keeps the bundle ID, so macOS doesn't ask about notifications again.

## Cost if wrong

Low: a check and a sentence in the README.
