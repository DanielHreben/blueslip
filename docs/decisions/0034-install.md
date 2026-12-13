# 0034. install shows every change and asks before making it, and touches only the owner's own files

- Status: Accepted
- Date: 2026-12-13

## Context

Blue Slip works by sitting in front of ssh and git's signing (0002). That means putting programs named `ssh`, `scp` and
`sftp` ahead of the real ones, and changing the owner's global git settings. Those are changes to how the owner's
everyday tools behave, so the owner should see each one before it happens. The system's own ssh is protected by macOS
and needs root to replace.

## Decision

`blueslip install`:

- links `ssh`, `scp`, `sftp`, `blueslip` and `blueslip-sign` in `~/.local/bin` to the blueslip binary;
- sets git's global `core.sshCommand` to that `ssh` link, so git goes through Blue Slip even when PATH is different, as
  it is for apps started from the Dock;
- sets git's global `gpg.ssh.program` to `blueslip-sign`, so only git's signing is wrapped, not every use of
  `ssh-keygen`;
- builds the notifier app, when the app is the configured notifier (0027).

It first lists what it will change, with each git setting's current value, and asks `[y/N]`. `--yes` skips the
question. Anything already right is left alone. If a link's place is taken by a file that isn't a link to blueslip, it
stops and asks the owner to move it. It ends by running `blueslip doctor`.

It doesn't edit PATH or shell files, and needs no root. Agent hooks are offered separately, each with its own question
(0035).

## Options considered

- **Show the changes, ask, then make them**: the owner sees every change to their tools, and running it again is safe.
- **Make the changes without asking**: one step fewer, but it changes global git settings and what `ssh` means without
  the owner seeing.
- **Print instructions only**: the owner stays in full control, but setup by hand is easy to get wrong.
- **Also fix PATH in the shell's startup file**: one less manual step, but shells and setups vary, and it reaches
  further into the owner's files than needed. doctor checks the PATH order instead.

## Consequences

- The owner puts `~/.local/bin` ahead of the real ssh on PATH themselves. Until they do, ssh typed in a terminal skips
  Blue Slip, though git doesn't.
- There's no `blueslip uninstall` yet (0036), and install doesn't back up the files it changes (0037). It shows each
  git setting's old value before replacing it, but doesn't keep it.
- The links point at the binary's real path, which is a problem for Homebrew's versioned folders (agenda 6a).
- The app is rebuilt on every run, which is also the fix for a stale app (0028).

## Cost if wrong

Low: the changes are a few links and two git settings, all easy to undo by hand.
