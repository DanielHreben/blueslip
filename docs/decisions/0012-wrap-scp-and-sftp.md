# 0012. scp and sftp are wrapped so their connections go through Blue Slip's ssh

- Status: Accepted
- Date: 2026-12-12

## Context

scp and sftp start ssh by its full path rather than through `PATH`, so they skip Blue Slip's stand-in for `ssh`
(0002). Their key agent prompts would come with no slip check, no notice and no log entry. Both let the caller choose
the ssh program they run, with `-S`.

## Decision

Blue Slip stands in for `scp` and `sftp` too (0008). It runs the real program with `-S` pointing at Blue Slip's `ssh`
link, so each connection is gated, announced and logged like any other ssh call. A call that chooses its own ssh with
`-S` is refused with a setup message, since it would go around Blue Slip.

## Options considered

- **Wrap scp and sftp**: they get the same slips, notices and log as ssh, with no gate code of their own.
- **Leave them out and tell agents to use rsync**: less code, but any agent that uses scp raises a prompt with no
  notice, which the owner's rule then refuses (0001), confusing both the agent and the owner.

## Consequences

- An agent's `scp` or `sftp` needs a slip, just like `ssh`.
- The notice and the log show the ssh command that scp or sftp builds, not the scp or sftp command itself.
- Spotting `-S` means following each program's own options, which differ between scp and sftp.
- rsync needs no stand-in, because it finds ssh through `PATH`. Other programs that start ssh by its full path still
  skip Blue Slip.

## Cost if wrong

Low: the wrapper is small and separate, and removing it means removing two links.
