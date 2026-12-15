# 0039. Settings live in one optional TOML file; a broken file fails closed

- Status: Accepted
- Date: 2026-12-15

## Context

Blue Slip has to work with no setup beyond install, but owners differ: which agents and terminals they use, how long a
slip lasts, where their key agent's socket is. Every request is a fresh process with no daemon, so settings are read
each time. A config that can't be read raises a question: carry on with the defaults, or stop?

## Decision

- One file, `~/.config/blueslip/config.toml`, in the same place on macOS as on Linux
  (`$XDG_CONFIG_HOME/blueslip/config.toml` when that's set elsewhere). It's optional. With no file, every setting has a
  default.
- The settings:
  - `mode`;
  - `approval_limit` and `reason_ttl`;
  - `escalation_window` and `escalation_threshold`;
  - `notifier`;
  - `backend` and `bitwarden_socket`;
  - `real_ssh` and `real_ssh_keygen`;
  - `agent_apps`, `terminal_apps` and `hook_patterns`.
- Each request reads the file afresh, so a change applies to the next request, with nothing to restart.
- An unknown setting, a bad value or a file that won't parse is an error. Blue Slip then switches to enforce mode and
  treats it as a setup problem (0023): every gated request is refused until the file is fixed, and doctor says what's
  wrong (0038).
- No environment variables change settings. The one exception is `BLUESLIP_BYPASS=1` for one command from the owner's
  terminal (0020).

## Options considered

- **TOML**: written by hand, allows comments, and has few surprises.
- **YAML**: familiar, but easy to get subtly wrong, for example with indentation and values that change type.
- **JSON**: no new dependency, but no comments, and awkward to write by hand.
- **Under `~/Library/Application Support` on macOS**: the platform's convention, but harder to find, and it differs
  from Linux and from where people keep their dotfiles.
- **Fall back to the defaults when the file is broken**: requests keep working, but a typo in `mode = "enforce"` would
  quietly switch protection off.

## Consequences

- A typo stops every gated request in its tracks. That's loud, and it's meant to be.
- Agents run as the owner, so they can edit the file and switch to log-only (0001). The log records the mode of every
  request (0032), so the switch shows.
- Renaming or removing a setting breaks existing configs, as with `notifier = "macos"` (0031).
- Reading TOML needs one dependency.

## Cost if wrong

Low: it's one file format and one loader.
