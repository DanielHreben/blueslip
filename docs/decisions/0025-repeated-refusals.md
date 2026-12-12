# 0025. Repeated refusals change the message, and never block

- Status: Accepted
- Date: 2026-12-12

## Context

When the owner refuses a request, or doesn't answer in time, an agent may try again, and each try raises another
prompt. Every refusal message already says not to retry, but an agent that keeps going needs a stronger signal.
Blocking further requests outright would need stored state that could lock out legitimate work, and someone would
have to clear it.

## Decision

In enforce mode, when a request is refused by the owner or the key agent, or times out, and it is the third such
request from the same folder within 10 minutes, its message changes to "several requests refused in a row; stop and
ask the owner", with its own exit code (84). Nothing else changes: no state is stored, and the next request with a
slip goes ahead as usual. Refusals for a missing slip don't count. The count and the window are settings
(`escalation_threshold`, `escalation_window`).

## Options considered

- **Change only the message**: a stronger signal without any state that could lock out legitimate work, and it clears
  itself as the window passes.
- **Block the folder for a while**: stops the prompts, but blocks good requests too, and needs a way to unblock.
- **No escalation**: simplest, and every refusal already says not to retry.

## Consequences

- An agent that ignores the message can keep raising prompts, and the owner keeps refusing them (0001).
- Approvals in between don't reset the count: it counts refusals within the window, not strictly in a row.
- Log-only mode never escalates.

## Cost if wrong

Low: it's one message and two settings.
