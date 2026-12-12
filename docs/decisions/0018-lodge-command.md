# 0018. Agents lodge a slip with `blueslip lodge "<why>"`, and the verb is required

- Status: Accepted
- Date: 2026-12-12

## Context

Agents run Blue Slip's command before a push, a signed commit or an ssh session, usually following instructions they
read once. The command has to be easy to get right, and it shares the `blueslip` program with other commands:
checking the setup, installing, and reading the log.

## Decision

An agent lodges a slip with `blueslip lodge "<why>"`, optionally with `--key`, `--to`, `--repo` and `--ttl`. The verb
is required: `blueslip "<why>"` is a usage error (exit 2). When the first argument looks like a reason, the error
suggests the right command.

## Options considered

- **A required verb, `lodge`**: says what it does, a reason can never be taken for another command, and there's room
  for more commands later.
- **The reason first** (`blueslip "<why>"`): shortest to type, but a one-word reason that matches a command, such as
  "install", would run that command instead.
- **A separate program** (`blueslip-lodge "<why>"`): no confusion with other commands, but one more name to install
  (0008).

## Consequences

- An agent that leaves out the verb gets exit 2 and the exact command to run instead.
- Instructions for agents, and the Claude Code hook, use `lodge`.

## Cost if wrong

Medium: changing the command means updating every agent's instructions.
