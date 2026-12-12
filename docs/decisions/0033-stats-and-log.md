# 0033. stats and log read the request log and summarise it on the command line

- Status: Accepted
- Date: 2026-12-13

## Context

Blue Slip's other job is measuring prompts (0001). It should be able to answer: how many prompts did the owner get, how
long did they wait, which key and which app asked, what was refused, and which agents keep asking without a slip. The
log (0032) holds the answers. The owner shouldn't need another tool to read them.

## Decision

- `blueslip stats` summarises the log since midnight, or over `--since <duration>`. It shows:
  - how many prompts there were and the median wait;
  - how many approvals took under a second, counted as "no prompt shown": the key agent let them through without
    asking;
  - prompts per key, split by app;
  - a count for every outcome other than approved;
  - requests without a slip, by app and folder.
- `blueslip log` prints the last entries as JSON lines: 20 by default, or `--last N`, `--since <duration>`.
- Both read only through the storage interface (0032), so they cover the old file as well as the current one.
- A request counts as a prompt when the owner was asked: approved, refused or locked, timed out, escalated, or allowed
  without a slip in log-only mode.

## Options considered

- **Built-in command-line summaries**: no extra tool, and they work over ssh and in an agent's terminal.
- **Only the raw log, read with `jq`**: nothing to build, but every question means writing a query, and `jq` isn't
  always installed.
- **A dashboard or menu-bar app**: easier to glance at, but much more to build and keep running, for a tool that's
  mostly quiet.

## Consequences

- "No prompt shown" is a guess from timing: a fast human approval would count too.
- `--since` takes Go durations, so a week is `168h`; `7d` isn't accepted.
- The figures only reach as far back as the log does (about 20 MiB, 0032).
- `blueslip log` prints entries as they're stored, so its output changes when the entry format does.

## Cost if wrong

Low: they only read the log, and their output isn't meant to be parsed except `blueslip log`'s.
