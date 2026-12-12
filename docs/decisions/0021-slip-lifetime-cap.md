# 0021. A slip lasts at most 10 minutes

- Status: Accepted, not yet implemented
- Date: 2026-12-12

## Context

`--ttl` lets a slip last longer than the default (0017), for work that makes requests over several minutes. Nothing
caps it, so an agent can lodge a slip that lasts a day, turning it into the standing permission that 0017 avoids.

## Decision

A slip lasts at most 10 minutes by default; the cap is set with `reason_ttl_max` in the config. A longer `--ttl` is
cut to the cap: the slip is still lodged, and `blueslip lodge` says so on stderr. The cap also applies to the default
lifetime: a `reason_ttl` above it is cut to it.

## Options considered

- **Cut to a configurable cap**: agents keep working, and no slip outlives the cap.
- **Refuse a `--ttl` over the cap**: stricter, but costs the agent a failed lodge and a retry for nothing.
- **No `--ttl` at all**: every slip lasts the default. Simplest, but work that makes requests over several minutes
  needs repeated slips.
- **No cap**: an agent can lodge a slip for as long as it likes.

## Consequences

- Work that makes requests over more than 10 minutes needs a fresh slip partway through.
- The cap is in the config, which an agent can edit like any other file (0001). It guards against careless long
  slips, not determined ones.

## Cost if wrong

Low: one setting and one check.
