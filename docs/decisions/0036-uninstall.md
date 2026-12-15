# 0036. uninstall undoes what install did, and runs only from the owner's own terminal

- Status: Accepted, not yet implemented
- Date: 2026-12-15

## Context

install changes the owner's tools: links in `~/.local/bin`, two global git settings, the notifier app, and agents'
hooks (0034, 0035). Removing Blue Slip by hand means knowing all of them, and git's old values are lost. An agent
that's been refused could also remove Blue Slip to get past it, so uninstall shouldn't make that a single command an
agent can run.

## Decision

- install keeps a record of every change it makes, with the value or file it replaced, in Blue Slip's data folder.
- `blueslip uninstall` lists what it will undo and asks `[y/N]`; `--yes` skips the question. It:
  - removes the links in `~/.local/bin` that point at blueslip;
  - puts each git setting back to the value install recorded, or unsets it if there was none;
  - removes each agent's hook, through its integration (0035);
  - removes the notifier app.
- It undoes only what's still Blue Slip's. A link that now points elsewhere, or a git setting the owner has changed
  since, is left alone, and uninstall says so.
- Without a record, for example after an install by an older version, it removes what clearly belongs to Blue Slip:
  links to blueslip, git settings that point at its links, its hooks, and the app.
- It keeps the config, the log and slips, and says where they are. It doesn't remove the blueslip binaries, and says
  how to.
- It runs only from the owner's own terminal (0020). Called from an agent, it refuses and tells the agent to ask the
  owner.

## Options considered

- **A recorded install, undone change by change**: puts back exactly what was there, and leaves alone what the owner
  changed since.
- **Keep whole copies of the files and restore them**: simple, but it throws away every change made since install, and
  the copies may hold secrets.
- **Instructions in the README only**: nothing to build, but easy to get half right, and git's old values are lost.
- **Allow it from agents too**: simpler, but it makes switching Blue Slip off one command away for an agent that's been
  refused.

## Consequences

- An agent can still undo Blue Slip by hand: unset the git settings or delete the links (0001). Uninstall just doesn't
  do it for them.
- Running uninstall then install again leaves things as they were.
- Removing the config and log is the owner's job, by hand.

## Cost if wrong

Low: it only reverses install, and leaves alone anything it doesn't recognise.
