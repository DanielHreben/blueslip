# 0045. With no list of key agents, every supported agent is guarded at its default socket

- Status: Accepted, not yet implemented
- Date: 2026-12-16

## Context

0040 lets the config list the key agents to guard, and with no list guards only Bitwarden. With a second back-end
(0044), that default fails most owners who don't use Bitwarden. A Secretive user who installs Blue Slip and changes
nothing has every request pass ungated, while doctor fails because Bitwarden doesn't answer. Blue Slip exists to stop
keys being used without a reason, so the default should guard the keys people have.

## Decision

The config lists the key agents to guard, as in 0040:

```toml
[[key_agent]]
backend = "secretive"
# socket = "..."   optional; each back-end knows its default
```

- With no list, every back-end Blue Slip has is guarded at its default socket. A back-end with no default socket on
  this platform is left out.
- A request is gated when the socket it would use belongs to any guarded agent (0010, 0011). This compares paths, so it
  costs nothing per request. The notice and the log say which agent.
- doctor checks each guarded agent (0038). With a list, an agent that doesn't answer fails, as before. With no list,
  an agent whose socket isn't there is reported as not found and doesn't fail; doctor fails only if no agent answers.
- An owner who wants fewer agents guarded writes the list.
- `backend` and `bitwarden_socket` stay invalid, and a config that has them fails closed (0039).
- The same back-end can be listed twice with different sockets.

## Options considered

- **Every supported agent at its default socket, unless a list says otherwise**: new owners are guarded whichever agent
  they use, with nothing to write.
- **Bitwarden only (0040), with install adding the entry when it finds another agent running**: explicit, but install
  would start editing the TOML config, which needs its own record and undo (0036, 0037).
- **Bitwarden only, with doctor saying what to add**: least work, but every owner of another agent has to edit the
  config by hand before anything is guarded.

## Consequences

- Each new back-end is guarded by default for owners without a list. Adding one changes what those owners have gated.
- An owner with keys in two agents, one of which they don't want guarded, must write a list.
- A config with a list behaves as under 0040.

## Cost if wrong

Low: it changes only what the empty config means. Going back to one default agent is a one-line change, plus doctor's
"not found" rule.
