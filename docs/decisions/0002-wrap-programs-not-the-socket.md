# 0002. Blue Slip wraps ssh and ssh-keygen instead of proxying the key agent's socket

- Status: Accepted
- Date: 2026-12-12

## Context

To act before a request reaches the key agent, Blue Slip has to sit somewhere on the path to it. There are two
places: in front of the programs that talk to the key agent (`ssh` for logins, `ssh-keygen` for git's commit
signing), or in front of the key agent's socket itself.

## Decision

Blue Slip stands in for `ssh` and for git's signing program. Links that come before the real programs on `PATH` and
in git's settings run Blue Slip first. Blue Slip checks for a slip, posts the notice, then runs the real program,
which talks to the key agent as usual.

## Options considered

- **Wrap the programs**: the key agent's prompt still names `ssh` or `ssh-keygen` as the program asking, which is
  what the owner's rule in 0001 checks. Blue Slip sees the full command, the folder and the process asking, so the
  notice can say what is being done.
- **Proxy the socket**: would catch every client, including ones that skip `PATH`. But the key agent's prompt would
  name the proxy for every request, so the owner could no longer tell `ssh` from anything else. The proxy also sees
  only "sign this with that key", not the command or the folder.
- **Both, with the proxy as a boundary**: the proxy, running as a separate user, would let only Blue Slip's own
  `ssh` and `ssh-keygen` through, and the stand-ins would supply the command and folder. Every key use would then
  carry a slip, a notice and a log entry, though the reason could still be a lie. But it needs a key agent that runs
  apart from the user's processes. Bitwarden's runs as the user, with a socket any of the user's processes can open,
  so this would mean another key agent, admin rights, and prompts that name the proxy instead of the program asking.

## Consequences

- Blue Slip has to come before the real `ssh` on `PATH`, and git has to point at it; setup and its checks look after
  both.
- Programs that start the real `ssh` by full path, or talk to the socket directly, skip Blue Slip unless they are
  handled one by one.
- Every `ssh` call goes through Blue Slip, so it must start fast when no key is involved.

## Cost if wrong

Medium: a proxy could be added later alongside the wrappers. It only becomes a boundary with a key agent that runs
apart from the user's processes, and the owner's rule in 0001 would then move from the key agent's prompt to Blue
Slip's notice.
