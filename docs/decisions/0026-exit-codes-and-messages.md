# 0026. Blue Slip's refusals have their own exit codes, and say what to do next

- Status: Accepted
- Date: 2026-12-12

## Context

Agents act on exit codes and stderr. An agent that decides a tool is broken works around it: it calls `/usr/bin/ssh`,
turns off git signing, or edits the config, which defeats Blue Slip. So each refusal has to say what happened, whether
it's intended, and exactly what to do next. ssh uses 255 for its own errors.

## Decision

Every message starts with `blueslip:`. Each kind of refusal has its own exit code, clear of ssh's and ssh-keygen's
own:

| Exit | Meaning | The message says |
|---|---|---|
| 2 | usage error | the right form of the command |
| 80 | no slip lodged | it's intended, not a fault; lodge one and retry once, with the exact command |
| 81 | the owner refused, or the key agent is locked | don't retry or work around it; tell the owner and stop |
| 82 | no approval within the limit | don't retry or work around it; tell the owner and stop |
| 83 | setup problem | run `blueslip doctor`; don't call ssh directly; tell the owner |
| 84 | several refusals in a row | stop and ask the owner |

Otherwise the real program's exit code passes through. The key agent can't tell a refusal from a locked agent (ssh
sees the same error for both), so they share one code.

## Options considered

- **Own codes, with the next step in the message**: an agent can act on the code alone, and the message tells it what
  to do.
- **ssh's own codes, with only a message**: nothing new to learn, but a refusal looks like any other ssh failure
  (255), so agents retry or work around it.
- **One code for every refusal**: simpler, but the right next step differs: lodge and retry, or stop.

## Consequences

- Agents' instructions and the README list the codes and what to do for each.
- After approval the real program's exit code passes through, so a remote command that exits with 80–84 looks like
  one of Blue Slip's codes. Only the message on stderr tells them apart.

## Cost if wrong

Medium: agents' instructions depend on the codes, so changing them means updating every agent.
