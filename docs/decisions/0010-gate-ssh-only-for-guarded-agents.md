# 0010. An ssh request is gated only when it would use a key agent Blue Slip has a back-end for

- Status: Accepted
- Date: 2026-12-12

## Context

Most `ssh` calls that go through Blue Slip never need a key from the key agent it guards. Some are ssh's own queries
and control commands (`-G`, `-V`, `-Q`, `-O`). Others connect with another key agent or a key file. Which key agent a
connection would use is set by the user's ssh config (`IdentityAgent`, falling back to `SSH_AUTH_SOCK`), which can
depend on host aliases, `Match` blocks and included files.

## Decision

Blue Slip asks the real `ssh` how it would connect, by running `ssh -G` with the same arguments. It gates the request
only when the key agent ssh would use has a back-end (0003). ssh's own queries and control commands, and calls
without a destination, pass straight through.

## Options considered

- **Ask the real ssh (`ssh -G`)**: gives ssh's own answer, following the user's whole config, for the cost of one
  extra start of ssh, without a network connection.
- **Read the ssh config itself**: no extra process, but ssh's config language (`Match`, `Include`, tokens) is large
  and easy to get wrong, and a wrong answer means wrong gating.
- **Gate every ssh call**: simplest, but asks for slips on connections that never reach the key agent, which is the
  noise Blue Slip exists to cut.

## Consequences

- Every `ssh` call with a destination costs one extra quick start of the real ssh.
- Gating is decided before connecting, so a request can be gated even when, in the end, the key agent isn't asked.
- `Match exec` commands in the user's ssh config run one extra time, for the `ssh -G`.

## Cost if wrong

Low: the check sits in one place. A wrong answer either asks for a slip needlessly or lets a request reach the key
agent ungated, where the key agent's own prompt still catches it (0001).
