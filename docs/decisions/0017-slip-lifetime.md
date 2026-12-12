# 0017. A slip isn't used up; it lasts 2 minutes by default

- Status: Accepted
- Date: 2026-12-12

## Context

One action can make several requests: a push can open more than one connection, and a rebase signs many commits. An
agent can't know in advance how many. A slip that lasts too long, though, becomes a standing permission rather than a
reason for what's happening now.

## Decision

A slip covers any number of requests until it expires. It lasts 2 minutes by default. The default can be changed in
the config (`reason_ttl`), and a single slip can ask for a different lifetime with `--ttl`. Expired slips are deleted
the next time slips are checked.

## Options considered

- **Reusable until it expires, 2 minutes by default**: one slip covers everything a single action does, and a
  forgotten slip soon stops covering anything.
- **Used up by one request**: tightest, but an action that makes several requests needs several slips, and the agent
  can't know how many.
- **A long default, such as an hour**: fewer refusals, but a slip turns into a standing permission, and its reason no
  longer describes what's happening.

## Consequences

- While it lasts, a slip also covers requests in the same folder that it wasn't meant for.
- An agent that lodges a slip and then does long work before pushing gets a refusal, and lodges again.
- Nothing caps `--ttl`, so an agent can lodge a slip that lasts as long as it likes.

## Cost if wrong

Low: it's one setting and one check, and agents' instructions don't depend on the exact lifetime.
