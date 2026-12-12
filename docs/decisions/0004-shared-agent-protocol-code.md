# 0004. Back-ends share one implementation of the standard SSH agent protocol

- Status: Accepted, not yet implemented
- Date: 2026-12-12

## Context

Most key agents speak the standard SSH agent protocol over a socket. Blue Slip's Bitwarden back-end (0003) uses only
that protocol: connect, list keys, find a key's name by its fingerprint, check the agent answers. Its only
Bitwarden-specific parts are its name and its default socket path. But that protocol code sits inside the Bitwarden
back-end, so a second key agent would mean copying it.

## Decision

The standard SSH agent protocol is implemented once and shared by back-ends. A back-end for a key agent that speaks
it supplies only its name and its default socket path. A key agent that behaves differently can still have its own
back-end, implementing the interface directly.

## Options considered

- **One shared implementation**: a new back-end is a few lines, and a fix to the protocol code reaches every
  back-end.
- **Each back-end its own copy**: each stands alone, but fixes have to be made in every copy.
- **One generic back-end, configured only by socket**: least code, but logs and setup checks could no longer name the
  key agent or give advice specific to it.

## Consequences

- Adding a key agent that speaks the standard protocol needs no protocol code.
- The Bitwarden back-end becomes a name and a socket path on top of the shared code.

## Cost if wrong

Low: it changes only how the code is arranged inside one package. Users see no difference.
