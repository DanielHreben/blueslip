# 0035. install offers each agent's hook on its own, through one integration interface

- Status: Accepted, not yet implemented
- Date: 2026-12-13

## Context

Agent hooks are optional (0019). Today the owner copies a hook's settings into the agent's config by hand. Nothing
checks that it's there, so a missing hook shows up only as refusals. The core knows nothing about particular agents
(0019), and install asks before changing anything (0034).

## Decision

Each agent's integration implements one interface:

- whether its agent is installed on this machine;
- handling the agent's hook call;
- the change to the agent's settings that installs its hook, shown before it's made;
- a check for `blueslip doctor`: hook installed, missing, or out of date.

`blueslip install` first makes the core changes, behind its one question (0034). Then, for each agent it finds without
a hook, it shows that hook's change to the agent's settings and asks about it on its own. A no skips that hook only.
`--yes` answers yes to every question, the hooks of all agents found included. The edit leaves everything else in the
agent's settings as it was. If the file can't be read safely, install changes nothing and prints what to add by hand.

`blueslip doctor` lists every agent it finds and whether its hook is installed. Install and doctor know only the
interface, so adding an agent means adding files.

## Options considered

- **install finds agents and asks about each hook on its own**: one command for a new user, and hooks stay opt-in.
- **install adds every hook it finds, under its one question**: simplest to use, but saying yes to Blue Slip means yes
  to every hook, so hooks are on by default.
- **A separate install command per agent**: the most explicit, but one more command to know about, and setup is spread
  out.
- **By hand only (today)**: Blue Slip never edits another tool's settings, but setup is easy to get wrong and nothing
  checks it.
- **Through the agent's own extension system, such as a Claude Code plugin**: Blue Slip edits nothing, but it only
  works for agents that have one, and it's one more thing to publish.
- **`--yes` for the core only, hooks skipped**: scripts never switch hooks on by surprise, but an unattended install is
  then incomplete.

## Consequences

- Blue Slip edits another tool's settings file. A mistake there could break the agent, so the edit is shown first, the
  file is backed up before it's changed (0037), and it's left alone when it can't be read safely.
- With `--yes`, every agent found gets its hook. A script that wants Blue Slip without hooks can't say so yet.
- A no isn't remembered: install asks again each time it runs, which also catches a hook that's gone missing.
- `blueslip uninstall` removes the hooks along with the rest (0036).
- The per-agent READMEs under `integrations/` stay, as the manual way.

## Cost if wrong

Medium: a bad edit to an agent's settings breaks that agent until it's fixed by hand.
