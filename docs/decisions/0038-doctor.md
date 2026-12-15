# 0038. doctor checks everything Blue Slip depends on, and says how to fix each problem

- Status: Accepted
- Date: 2026-12-15

## Context

Blue Slip depends on a chain of things outside it: PATH order, git's settings, the real ssh, the key agent, writable
folders and notification permission. When one link breaks, the owner sees either refusals (enforce) or warnings
(log-only) (0023), and needs one place that says what's wrong and how to fix it.

## Decision

`blueslip doctor` prints one line per check, `ok`, `warn` or `FAIL`, with the fix for anything that isn't ok. It exits 1
if anything failed. It checks:

- the config is valid, and which mode it sets;
- the first `ssh` on PATH is blueslip, and `scp` and `sftp` reach it too;
- git's `core.sshCommand` and `gpg.ssh.program` point at Blue Slip's links, by the right names (0008);
- a real `ssh` and `ssh-keygen` exist besides blueslip;
- the key agent answers, listing the names of its keys;
- the folders for slips and the log can be written;
- the notifier app is there, and notifications are allowed;
- hosts that use ProxyJump, as a warning only (0013).

It changes nothing. Its only side effects are a test notice and, the first time, macOS asking whether to allow
notifications. install ends by running it (0034), and setup-problem messages point to it (0026).

## Options considered

- **One command that checks everything and gives the fix**: one thing to run, and the answer says what to do.
- **Checks only inside install**: fewer commands, but nothing to run when things break later.
- **Rely on the messages requests print (0023)**: no extra command, but a request reports only the first problem it
  hits, and only when something needs a key.

## Consequences

- doctor is the only part of Blue Slip that asks the key agent which keys it holds (0030).
- A request checks only what it needs, as it goes (0023), so a request can pass while doctor reports a problem with
  something it didn't use.
- The checks are one list in one function today. Notifiers (0031), agent integrations (0035) and storage (agenda 26a)
  will each add their own.
- Two fix texts are wrong today:
  - for the app, "notices" says "test notice posted" when it only checked permission;
  - the ProxyJump warning is out of date (0013, agenda follow-ups).

## Cost if wrong

Low: it only reads and reports.
