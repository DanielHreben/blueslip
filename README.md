# Blue Slip

Named for the NSW blue slip: no slip, no rego. Here: no slip, no key.

Blue Slip (`blueslip`) wraps `ssh` and git's SSH commit signing for people who run AI coding agents with an SSH key
agent that asks for approval on every use (Bitwarden's SSH agent, or Secretive). Before a request reaches the key agent,
Blue Slip:

1. checks that the agent lodged a slip first, saying why (`blueslip lodge "push the spec"`);
2. posts a notice saying which key, for which app, folder and command, and why;
3. runs the real `ssh` or `ssh-keygen`, so the key agent's own prompt still names it;
4. logs the request: who asked, the reason, how long the approval took, and the outcome.

**It is not a security boundary against code already running as your user.** Such code can lodge a slip, fake a
notice, or call the real `ssh` or the agent socket directly. Blue Slip cuts noise, explains prompts and measures them;
the key agent's own prompt stays the trusted one.

## Requirements

- macOS. Version 0.5 is macOS-only: the code builds elsewhere, but process lookup and notices have no other
  implementation yet.
- A supported key agent: the Bitwarden desktop app with its SSH agent turned on, or
  [Secretive](https://github.com/maxgoedjen/secretive) (see [Secretive](#secretive)).
- Go 1.27.3 or later, to install.

## Install

With Homebrew:

```bash
brew tap DanielHreben/blueslip https://github.com/DanielHreben/blueslip
brew trust --formula danielhreben/blueslip/blueslip   # Homebrew loads formulae from a new tap only once trusted
brew install blueslip
```

Or with Go:

```bash
go install github.com/DanielHreben/blueslip/cmd/...@v0.5.0   # blueslip and blueslip-notify
```

Then:

```bash
blueslip install   # links ~/.local/bin/ssh, blueslip, blueslip-sign, scp and sftp, points git at them, builds ~/Applications/BlueSlip.app; asks first
blueslip doctor
```

`blueslip install` then offers the hook of each coding agent it finds, each with its own question (`--yes` answers yes
to all). Run `blueslip install` again after every upgrade: it rebuilds the app for the new version, and
`blueslip doctor` fails until it has. `blueslip uninstall`, run from your own terminal, undoes what install did and
keeps the config, the log and slips. `~/.local/bin` must come before the real `ssh` on `PATH`. Settings live in `~/.config/blueslip/config.toml`
(all optional):

```toml
mode = "log-only"          # or "enforce"
approval_limit = "2m"      # give up waiting for an approval after this
reason_ttl = "2m"          # how long a lodged slip lasts
reason_ttl_max = "10m"     # no slip lasts longer, whatever --ttl says
notifier = "app"           # BlueSlip.app, "osascript" (banners that vanish), or "none"

# The key agents to guard. Without a list, every supported agent at its default socket:
# Bitwarden's and Secretive's. A list guards only the agents it names.
# A table comes after every top-level setting: the keys that follow it belong to it.
[[key_agent]]
backend = "bitwarden"          # or "secretive"
# socket = "~/Library/Containers/com.bitwarden.desktop/Data/.bitwarden-ssh-agent.sock"
```

Without a list, `blueslip doctor` shows an agent that isn't running as not found (or as not running, when it left
its socket behind), and fails only when no agent answers. With a list, every agent on it must answer.

**Modes.** `log-only` (the default) refuses nothing: requests without a slip are logged as `would-refuse`, and setup
problems only print a warning. `enforce` refuses requests without a slip before the key agent is asked, and refuses
everything while the setup is broken. The approval limit applies in both.

## For agents

Lodge a slip saying why before any `ssh`, `git push`, or signed commit, then run it:

```bash
blueslip lodge "push the spec"                                          # for this repo, any key and host, for 2 minutes
blueslip lodge "deploy the site" --key deploy --to server.example.com   # narrower
```

When Blue Slip stops a request, it says why on stderr and exits with its own code:

| Exit | Meaning | What to do |
|---|---|---|
| 2 | usage error, e.g. no `lodge` | fix the command (stderr shows the right form) |
| 80 | no slip lodged (intended, not a fault) | lodge one, retry once |
| 81 | the owner refused, or the key agent is locked | don't retry or work around it; tell the owner and stop |
| 82 | no approval within the limit | don't retry or work around it; tell the owner and stop |
| 83 | setup problem | run `blueslip doctor`; don't call ssh directly; tell the owner |
| 84 | several refusals in a row | stop and ask the owner |

Claude Code can lodge slips automatically: `blueslip install` offers its hook. See
[`integrations/claude-code`](integrations/claude-code/README.md).

## For the owner

Approve a key-agent prompt only when **a notice came first** and the agent's prompt names **`ssh` or `ssh-keygen`**.
A prompt with no notice before it, or naming anything else (`node`, `python3`), is something going around Blue Slip:
refuse it.

Your own commands in Terminal or iTerm need no slip. If Blue Slip itself is broken, `BLUESLIP_BYPASS=1` skips it for
one command from your terminal (logged), or call the real `ssh` by its full path.

```bash
blueslip stats     # today: prompts, waits, refusals, requests without a slip
blueslip log --last 20
blueslip log --show   # opens the log in TextEdit
```

## Notifications

Notices come from `~/Applications/BlueSlip.app` ("Blue Slip" in Notification settings), a small app `blueslip install`
builds and signs locally (macOS shows notifications only for an app). macOS asks once to allow them. They use the
*alert* style, so they stay until you close them; **Show log** (or clicking the notice) runs `blueslip log --show`. The
title is the key and where it goes, the subtitle the app and folder, the body the reason and the command. When more
than one key agent is guarded, the subtitle also names the agent.

There's no fallback between notifiers: if the one the config names can't post, the request warns and `blueslip doctor`
says why. After upgrading blueslip, run `blueslip install` again: it rebuilds the app, and doctor fails until then.

## Secretive

Secretive keeps keys in the Mac's Secure Enclave and speaks the same agent protocol as Bitwarden, so Blue Slip guards
it the same way. Naming its keys takes more care:

- A key's Name, as Secretive shows it, never leaves Secretive. The comment in its public key is the Key Attribution,
  which is often the same for every key (`you@your-mac`).
- Its public key files sit in its app folder, `~/Library/Containers/com.maxgoedjen.Secretive.SecretAgent/Data/`, which
  macOS may not let your terminal or your coding agent read.

So, unless you take one of the steps below, a notice may show only "a Secretive key", and
`blueslip lodge --key` can't pick the key out. When the agent holds only one key, Blue Slip shows its attribution.

**Option 1: copy each public key into `~/.ssh`**, named after the key, and point `IdentityFile` or
`user.signingKey` there. Blue Slip then shows the file's name. To get the key, use Secretive's "Copy public key", or:

```bash
SSH_AUTH_SOCK=~/Library/Containers/com.maxgoedjen.Secretive.SecretAgent/Data/socket.ssh ssh-add -L
```

The downsides: each new key needs its own copy, and renaming a key in Secretive means renaming its copy. Public keys
aren't secret, so the copy itself costs nothing.

**Option 2: let the app read Secretive's folder.** When macOS asks whether an app may "access data from other apps",
allow it for the app that runs `ssh` and `git` (your terminal, or your coding agent's app). The downsides: the
permission covers every app's data, not just Secretive's, which is a lot to give a coding agent; it is granted per app;
and Blue Slip still shows the attribution rather than the Name, unless you set each key's attribution to its name.

`blueslip doctor` warns when it can't read the public key file in `user.signingKey`, and names both options.

A Secretive key without "Require authentication" signs without asking. For such a key, the slip and Blue Slip's notice
are the only check.

## Not covered in 0.5

- A `ProxyJump` leg is started by the real ssh, so it doesn't go through Blue Slip. Its prompt follows the final host's
  notice when that host is gated, and comes with none when it isn't. `doctor` warns about jump hosts.
- Programs that call `/usr/bin/ssh` or the agent socket directly.
- Linux, notices for remote devboxes.

## Development

```bash
make lint       # golangci-lint with nearly every check on (.golangci.yml says why each one off is off), macOS and Linux
make test       # unit tests, with the race detector
make cover      # every function covered, or listed in coverage-exclude.txt with the reason
make e2e        # builds blueslip and runs it in a throwaway HOME against a test key agent
make mutation   # gremlins mutation testing, with a floor on the share of mutants the tests catch
make ci         # all of the above, as CI runs them
```

The tools are pinned in the Makefile and built into `./bin`. Decisions and their reasons are in
[`docs/decisions`](docs/decisions/README.md).

## Licence

MIT. See [LICENSE](LICENSE).
