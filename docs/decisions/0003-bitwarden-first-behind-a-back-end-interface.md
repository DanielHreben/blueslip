# 0003. Blue Slip supports Bitwarden's SSH agent first, behind a small back-end interface

- Status: Accepted
- Date: 2026-12-12

## Context

Blue Slip gates only requests that will reach a key agent that asks for approval. Everything else, such as keys on
disk or other agents, passes through untouched. So Blue Slip has to recognise that key agent's socket, and be able to
talk to it to check that it answers. The maintainer uses Bitwarden's SSH agent; other key agents that ask for approval
exist.

## Decision

Blue Slip ships one back-end, for Bitwarden's SSH agent. Back-ends sit behind a small interface: recognise the
socket, name a key, check the agent answers. Supporting another key agent means adding a back-end, not redesigning
Blue Slip. Requests to any key agent without a back-end pass through ungated.

## Options considered

- **Bitwarden first, open to more**: covers the maintainer's setup now, at the cost of one small interface.
- **Bitwarden only, for good**: slightly less code, but shuts out other people's setups once the project is public.
- **Several from the start**: wider reach, but each needs testing against the real app, and the maintainer uses only
  one.

## Consequences

- People using other key agents can't rely on Blue Slip until someone adds a back-end for theirs.

## Cost if wrong

Low: the interface is small, and adding or dropping a back-end touches one package and the config.
