# 0040. Several key agents can be guarded at once, each listed with its back-end and socket

- Status: Accepted, not yet implemented
- Date: 2026-12-15

## Context

The config picks one back-end (`backend`), and its socket is set by a setting named after it (`bitwarden_socket`). An
owner with two key agents, for example Bitwarden for work and 1Password for personal keys, can guard only one, and
requests to the other pass ungated (0010). Each new back-end would also add its own `<name>_socket` setting.

## Decision

The config lists the key agents to guard:

```toml
[[key_agent]]
backend = "bitwarden"
# socket = "..."   optional; each back-end knows its default
```

- With no list, the default is one entry: Bitwarden at its default socket.
- A request is gated when the socket it would use belongs to any listed agent (0010, 0011). The notice and the log say
  which one.
- doctor checks each listed agent (0038).
- `backend` and `bitwarden_socket` go. A config that still has them is invalid and fails closed (0039).
- The same back-end can be listed twice with different sockets.

## Options considered

- **A list of key agents, each with a back-end and an optional socket**: any mix of agents, and one setting name for
  every back-end.
- **One back-end at a time (today)**: simplest, but a second key agent is never guarded.
- **Keep `<name>_socket` per back-end and guard every back-end whose socket exists**: no list to write, but the settings
  grow with each back-end, and the owner can't leave one out.

## Consequences

- Existing configs with `backend` or `bitwarden_socket` must be changed. Configs without them keep working.
- A back-end that speaks the standard protocol needs only its name and default socket (0004).
- The log already records the back-end's name (0032). With two entries for the same back-end, the socket tells them
  apart.
- `KeyName` leaves the back-end interface: nothing uses it since 0030.

## Cost if wrong

Low: it's how the config names the agents, and the gate already asks "is this socket guarded?".
