# 0043. Code outside storage knows only the storage interface, including how to show the log

- Status: Accepted, not yet implemented
- Date: 2026-12-15

## Context

Reading and writing the log and slips go through one storage interface (0032). Anything else that assumes how the log
is kept, such as where it lives, how to open it or what to check, ties the rest of Blue Slip to one kind of store. A
different store, such as SQLite or a shared collector, should then need no changes outside its own code.

## Decision

- **Showing the log is part of the contract**: each store implements showing the log to the owner. It's called
  whenever the owner wants to see the log: from the notice's Show log button, or by running `blueslip log --show`. For
  the file store that opens the log in TextEdit. Another store shows it however suits it.
- **The notifier knows nothing about the log**: Show log, or clicking the notice, runs `blueslip log --show`. The
  notice carries no path.
- **Its own checks**: the store gives doctor its own checks, with their fixes, as notifiers do (0031).
- **Chosen in one place**: stores are built through a list of the ones available, like notifiers. There's one, so it
  needs no setting yet.

## Options considered

- **The store shows the log itself, called through blueslip**: works for any store, and the notifier stays the same
  whatever the store is.
- **The store gives a link, and the notifier opens it**: simple for files, but a store such as SQLite has nothing a link
  could usefully open.
- **Leave the store's details where they are used**: fewer moving parts today, but every new store means changes across
  Blue Slip.

## Consequences

- Show log starts blueslip, so the notice has to know how to call it. That's the stable path install links to (0042).
- `blueslip log --show` lets the owner open the log from a terminal too, whatever the store.
- This is the storage part of 0006, as 0031 is the notifier part.

## Cost if wrong

Low: it changes how the code is arranged. Users see no difference, apart from the new `--show`.
