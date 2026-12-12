# 0027. Notices come from a small app built on the owner's Mac

- Status: Accepted
- Date: 2026-12-12

## Context

The key agent's prompt says only that ssh or ssh-keygen wants a key. It doesn't say which agent asked, from which
folder, or why. Blue Slip posts a notice just before the prompt, and the rule for the owner is to approve only when a
notice came first. So a notice has to be noticed, and stay until it's read.

macOS ties notifications to an app. A command-line program can only post through osascript. Those notices are
labelled as Script Editor's, they're banners that disappear after a few seconds, and clicking one opens Script Editor.
An app that runs on any Mac without warnings has to be signed and notarised, which needs a paid Apple developer
account.

## Decision

`blueslip install` builds `~/Applications/BlueSlip.app` on the owner's Mac from the `blueslip-notify` binary. The app
is signed ad hoc, registered with macOS, and has no Dock icon. It posts through macOS's notification framework in alert
style, so notices stay until they're closed. Each notice has a **Show log** button that opens the request log, and
clicking the notice does the same.

blueslip starts the app in the background for each notice and doesn't wait for it. Today, if the app is missing,
notices fall back to osascript; 0031 removes that fallback. `notifier = "none"` turns notices off. A notice that fails
to post is only a warning: it never refuses a request.

## Options considered

- **An app built and signed on the owner's Mac**: it has its own name in Notification settings, alert style and a
  button. It needs no developer account, and because it's built locally, macOS doesn't quarantine it.
- **osascript only**: nothing to build, but the notices belong to Script Editor, disappear, and open Script Editor when
  clicked.
- **A signed and notarised app, shipped prebuilt**: works for anyone who downloads it, but needs a paid developer
  account and a release pipeline.
- **A third-party notifier, such as terminal-notifier**: one more thing for the owner to install, and the notices carry
  its name.

## Consequences

- The notifier uses cgo and Objective-C. It's a separate binary, so blueslip itself needs no cgo.
- macOS asks once whether to allow notifications from Blue Slip. `blueslip doctor` checks the answer and posts a test
  notice.
- macOS keeps that permission under the bundle ID `com.danielhreben.blueslip`. Changing the ID means asking again.
- The app holds its own copy of the notifier binary, so after an upgrade it can be older than blueslip (next record).
- Notices are macOS-only. Another platform needs its own notifier behind the same small interface (`Post`, `Test`).

## Cost if wrong

Low: the notifier sits behind a two-method interface and can be replaced without touching the gate.
