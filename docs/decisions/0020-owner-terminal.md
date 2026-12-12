# 0020. Requests from the owner's own terminal need no slip, and get no notice or approval limit

- Status: Accepted
- Date: 2026-12-12

## Context

The owner runs ssh and git too, from a terminal. They know why they're pushing, so a slip and a notice would only be
noise, and an approval limit could cut them off while they type a passphrase or answer a host-key question. But
agents also run in terminals, so Blue Slip has to tell the owner's commands from an agent's.

## Decision

A request counts as the owner's own when it has a controlling terminal, one of the processes it was started from is a
known terminal app, and none is a known agent app. Both lists are settings (`terminal_apps`, `agent_apps`), with
defaults for common terminals and agents. Such a request needs no slip and gets no notice and no approval limit, but
it is still logged, and in enforce mode a setup problem still stops it.

For when Blue Slip itself is broken, `BLUESLIP_BYPASS=1` skips it for one command. It works only from the owner's own
terminal, and is logged.

## Options considered

- **Recognise the owner's terminal from the processes it was started from**: no extra steps for the owner.
- **The owner lodges slips too**: one rule for everyone, but an extra step before every push, and the owner would soon
  stop reading notices about their own commands.

## Consequences

- An agent that isn't on the agent list and runs inside a terminal app counts as the owner: no slip, no notice. Adding
  it to `agent_apps` fixes that.
- With no approval limit, a request of the owner's that is left at a prompt waits until it's answered.
- The owner can always run the real ssh by its full path, which Blue Slip neither sees nor logs.

## Cost if wrong

Medium: wrong detection either stops the owner at their own terminal, or gives an agent the owner's freedom, which
shows only in the log.
