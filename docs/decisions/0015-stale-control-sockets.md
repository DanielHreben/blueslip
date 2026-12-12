# 0015. A shared-connection socket that doesn't answer is removed, and the request logs in afresh

- Status: Accepted
- Date: 2026-12-12

## Context

When a shared connection's main ssh process dies without cleaning up, its socket file stays behind. A stale socket
can leave a new ssh hanging or failing, and an agent waiting on it has nothing to tell it why.

## Decision

If the socket exists but `ssh -O check` fails, or doesn't answer within 3 seconds, Blue Slip removes the socket, as
long as it is a socket owned by the user. The request is then treated as a fresh login and gated as usual.

## Options considered

- **Remove it when the check fails or hangs**: requests don't hang on a dead connection, and the fresh login goes
  through the gate.
- **Remove it only when the check hangs**: keeps sockets that fail quickly, but a failed check already means there is
  no live connection behind it.
- **Leave sockets alone**: never touches the user's files, but a stale socket can keep ssh hanging until the approval
  limit, or for good on requests that have no limit.

## Consequences

- If a working shared connection fails its check for a passing reason, it loses its socket. Its process keeps running,
  but new sessions log in on their own.
- Only the user's own sockets are removed. Any other is left in place, and the request is treated as a fresh login.
- A stale socket adds up to 3 seconds to the first request that finds it.

## Cost if wrong

Low: at worst a working shared connection is dropped, and the next request logs in afresh, with a slip and a prompt.
