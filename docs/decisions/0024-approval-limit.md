# 0024. A gated request gets 2 minutes to be approved, and no limit after

- Status: Accepted
- Date: 2026-12-12

## Context

An agent that calls ssh while the owner is away waits at the key agent's prompt with nothing to end the wait, and the
key agent may never give up by itself. A stuck agent is worse than a refused one. But once a request is approved, the
work may need to run for a long time, such as a long deploy or `journalctl -f`.

## Decision

A gated request has 2 minutes to be approved; the limit is set with `approval_limit` in the config. If no approval
comes in time, Blue Slip stops the program and anything it started, logs the request as timed out, and exits 82 with
a message telling the agent not to retry. For a signature, approval means ssh-keygen finishing. For ssh, it means the
login completing, which Blue Slip detects through ssh's `LocalCommand`. After approval there is no limit. Requests
from the owner's own terminal (0020) and over a shared connection (0014) have no limit.

## Options considered

- **A limit on approval only, 2 minutes by default**: no agent waits forever, and approved work isn't cut short.
- **A limit on the whole command**: simpler to measure, but cuts off long approved work.
- **No limit**: never stops work, but an agent can hang forever when the owner is away.

## Consequences

- Gated ssh requests run with Blue Slip's own `LocalCommand`, which replaces any `LocalCommand` the user set for that
  host.
- An owner who takes longer than the limit to approve finds the request already stopped, and the agent is told not to
  retry.
- The limit applies in both modes (0022), including in log-only mode with a setup problem.

## Cost if wrong

Low: it's one setting. The only delicate part is detecting the ssh login.
