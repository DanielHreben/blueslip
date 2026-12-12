# 0023. When Blue Slip can't work properly, enforce mode refuses and log-only mode warns

- Status: Accepted
- Date: 2026-12-12

## Context

Blue Slip can find itself unable to do its job. It may be unable to read its config, write the folders for slips and
the log, see the processes a request came from, or run the real ssh. It then can't tell whether a request has a slip,
or record it. Letting such requests through quietly would make a broken setup look like a working one.

## Decision

In enforce mode, a setup problem refuses the request before the key agent is asked, with a message that names the
problem and points at `blueslip doctor` (exit 83). In log-only mode the request goes ahead with a warning on stderr,
and is logged as such if the log works. An invalid config file means enforce mode, whatever it says. Two problems
refuse in both modes: Blue Slip finding that it called itself, and scp or sftp being told to use another ssh.

## Options considered

- **Refuse in enforce mode, warn in log-only mode**: a broken setup never quietly turns into no protection, and
  log-only mode keeps its promise to refuse nothing.
- **Always let requests through**: agents are never blocked by Blue Slip's own faults, but a broken setup looks just
  like a working one, and requests reach the key agent unchecked.
- **Always refuse**: strict, but log-only mode would then break work it promised not to.

## Consequences

- In enforce mode, a broken Blue Slip stops every ssh connection and signature until it's fixed, because the problem
  is found before Blue Slip can tell whether a request is gated. The owner can get past it with `BLUESLIP_BYPASS=1`
  (0020).
- A mistake in the config file switches Blue Slip to enforce mode until it's fixed.
- Agents are told to stop and tell the owner, not to call ssh directly.

## Cost if wrong

Medium: getting this wrong either blocks all of the owner's ssh and signing, or lets a broken setup pass requests
unchecked.
