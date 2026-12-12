# 0013. ProxyJump legs aren't wrapped; setup checks warn about them

- Status: Accepted
- Date: 2026-12-12

## Context

With `ProxyJump`, the real ssh starts a second ssh for the jump host itself, by its own path rather than through
`PATH`. This was checked with OpenSSH 10.5 on macOS. The jump leg can ask the key agent for a key too, before the
final host's login.

## Decision

Blue Slip doesn't wrap the jump leg. The request for the final host is gated, announced and logged as usual, and the
jump leg runs inside it, under its approval limit. Setup checks warn about hosts in the user's ssh config that use
`ProxyJump`.

## Options considered

- **Leave the jump leg unwrapped, and warn**: no extra code. The final host's notice comes first, but it doesn't name
  the jump host, and the jump leg isn't logged on its own.
- **Route the jump leg through Blue Slip**: turn `ProxyJump` into a `ProxyCommand` that runs Blue Slip's ssh, so the
  jump leg gets its own slip check, notice and log entry. Needs care with chained jump hosts, users and ports.
- **Refuse `ProxyJump`**: no unexplained prompts, but breaks every setup that relies on a jump host.

## Consequences

- When the final host is gated, the jump host's prompt follows a notice that names only the final host.
- When the final host isn't gated but the jump host uses the guarded key agent, the jump host's prompt comes with no
  notice at all, and the owner's rule refuses it (0001).
- The setup check reads only the user's main ssh config file, so jump hosts set in included files or `Match` blocks
  get no warning.

## Cost if wrong

Low: routing the jump leg through Blue Slip can be added later, in the ssh wrapper alone.
