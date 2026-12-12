# 0014. Sessions over a live shared connection pass without a slip, with ssh's fallback to a fresh login turned off

- Status: Accepted
- Date: 2026-12-12

## Context

ssh can share one login among many sessions (`ControlMaster`, `ControlPath`, `ControlPersist`). A session over a live
shared connection logs in to nothing, so it never reaches the key agent. But if the shared connection refuses a new
session, ssh quietly falls back to a fresh login, and that does reach the key agent.

## Decision

When a live shared connection exists for the request (checked with `ssh -O check`, given 3 seconds), Blue Slip lets
the request through without a slip or a notice, and logs it as reused. It runs it with the key agent, keys,
passwords, jump hosts and new shared connections turned off, so ssh can't fall back to a fresh login by itself. If
the shared connection refuses the session, Blue Slip says so and sends the request through the gate as a fresh login.
It doesn't do that when the session may already have run: when the shared connection fails mid-session, or after a
signal or a timeout.

## Options considered

- **Let reused sessions pass, with the fallback turned off**: slips only for logins that reach the key agent, and
  nothing reaches the key agent past the gate.
- **Gate every request, shared or not**: simpler, but asks for slips and shows notices for sessions that raise no
  prompt.
- **Let reused sessions pass as they are**: simplest, but ssh's quiet fallback to a fresh login would reach the key
  agent with no slip check and no notice.

## Consequences

- Work over an existing shared connection needs no slip; only the first login does.
- A request is retried as a fresh login only when the shared connection clearly refused it, so a remote command never
  runs twice.
- Each gated request with a shared connection set up costs one extra `ssh -O check`.

## Cost if wrong

Medium: a mistake here either lets a fresh login past the gate, or runs a remote command twice.
