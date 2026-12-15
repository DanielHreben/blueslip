# 0037. Changes to other tools' files are checked before they're written, and written safely

- Status: Accepted, not yet implemented
- Date: 2026-12-15

## Context

install and uninstall change files Blue Slip doesn't own: the global git config, and agents' settings (0034, 0035,
0036). A bug, a crash part-way through, or a file in a shape Blue Slip didn't expect could break git or an agent.
uninstall's record (0036) can undo Blue Slip's own changes, but it can't repair a file a bad edit has broken. So instead
of keeping backup copies, every edit is made so it can't break the file.

## Decision

- **Git config**: changed only through `git config --global`, which finds the right file and writes it safely itself.
  Blue Slip never edits that file directly.
- **Agents' settings**: each edit adds or removes only the hook's own entry, and:
  - reads the file, and makes no change if it can't parse it;
  - keeps the other keys in their order and follows the file's own indentation;
  - writes the result to a temporary file in the same folder, with the same permissions;
  - reads that back and checks that the only difference from the original is the hook entry, and makes no change if
    anything else differs;
  - checks that the original hasn't changed since it was read, for example by the agent itself, and makes no change if
    it has;
  - then swaps the new file in, in one step.
- When the settings file is a link, for example into a dotfiles repository, the file it points to is edited, and the
  link stays.
- Whenever an edit is refused, Blue Slip says why and prints what to add or remove by hand.
- An edit goes into uninstall's record (0036) only after it has been written.

## Options considered

- **Checked edits, written safely, with no backups**: the file is either left as it was or changed in exactly one
  place. Nothing extra is kept, and there are no copies that may hold secrets.
- **Backup copies before each change**: easy to restore, but a second mechanism next to uninstall's record. The copies
  may hold secrets, and restoring one loses every change made since.
- **Rewrite the whole file from the parsed settings**: simplest, but it reorders keys and changes the layout, so the
  owner's file looks rewritten even when only one entry changed.

## Consequences

- A file Blue Slip can't parse or check is never changed, so in odd cases the owner adds the hook by hand.
- If an agent rewrites its settings at the same moment, the edit is refused, and running install again fixes it.
- Keeping key order and indentation needs more than Go's standard JSON package: either a careful text edit or a
  dependency.

## Cost if wrong

Medium: a mistake in the check could still let a bad edit through to an agent's settings.
