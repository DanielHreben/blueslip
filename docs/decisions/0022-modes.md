# 0022. Blue Slip has two modes, log-only and enforce, and log-only is the default

- Status: Accepted
- Date: 2026-12-12

## Context

Refusing requests before anyone knows how often agents would be refused risks breaking agents' work on the first
day. A period of measuring first shows what would be refused, and gives time to set up agents' instructions and
hooks.

## Decision

Blue Slip has two modes, set with `mode` in the config. In `log-only`, the default, nothing is refused: a request
without a slip goes ahead with a notice, and is logged as one that would have been refused. In `enforce`, a request
without a slip is refused before the key agent is asked. The approval limit applies in both.

## Options considered

- **Two modes, log-only by default**: a new install can't break anyone's work, and the log shows what enforce mode
  would refuse before it's switched on.
- **Enforce by default**: cuts prompts from the start, but agents meet refusals before their instructions or hooks are
  in place.
- **Enforce only**: simplest, but no way to measure first.

## Consequences

- In log-only mode, requests without a slip still reach the key agent and raise prompts. Only enforce mode cuts them,
  which is the first of Blue Slip's jobs (0001).
- Agents see the "no slip lodged" refusal only in enforce mode.
- Switching is one line in the config, and `blueslip stats` shows the requests without a slip to review first.

## Cost if wrong

Low: the default is one setting.
