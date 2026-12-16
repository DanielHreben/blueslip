# Decisions

Each file here records one decision about Blue Slip: what was chosen, what else was on the table, and why. Files are
numbered in the order the decisions were made. A record isn't rewritten later: a new record supersedes it, and the old
one's status says so.

## Format

`NNNN-short-slug.md`:

```markdown
# NNNN. <The decision, stated as a fact>

- Status: Accepted | Accepted, not yet implemented | Superseded by NNNN
- Date: YYYY-MM-DD

## Context
The problem that called for a choice, and the limits at the time.

## Decision
What Blue Slip does, stated so it can be checked against the code.

## Options considered
- **Chosen option**: why.
- **Alternative**: why not.

## Consequences
What it makes easy, what it costs, what it rules out.

## Cost if wrong
How hard it is to undo, and what would break.
```

## Index

| # | Decision | Status |
|---|---|---|
| [0001](0001-not-a-security-boundary.md) | Blue Slip is not a security boundary | Accepted |
| [0002](0002-wrap-programs-not-the-socket.md) | Blue Slip wraps ssh and ssh-keygen instead of proxying the key agent's socket | Accepted |
| [0003](0003-bitwarden-first-behind-a-back-end-interface.md) | Blue Slip supports Bitwarden's SSH agent first, behind a small back-end interface | Accepted |
| [0004](0004-shared-agent-protocol-code.md) | Back-ends share one implementation of the standard SSH agent protocol | Accepted |
| [0005](0005-macos-now-linux-left-open.md) | Blue Slip runs on macOS for now, with Linux left open | Accepted |
| [0006](0006-platform-code-behind-interfaces.md) | Platform-specific code lives behind interfaces, one implementation per platform | Accepted |
| [0007](0007-written-in-go.md) | Blue Slip is written in Go | Accepted |
| [0008](0008-one-program-several-names.md) | Blue Slip is one program that acts by the name it's called under | Accepted |
| [0009](0009-go-install-for-now.md) | Blue Slip is installed from source with go install, for now | Accepted |
| [0010](0010-gate-ssh-only-for-guarded-agents.md) | An ssh request is gated only when it would use a key agent Blue Slip has a back-end for | Accepted |
| [0011](0011-gate-signatures-with-the-guarded-agent.md) | A signing request is gated when it's a signature and the guarded key agent is in use | Accepted |
| [0012](0012-wrap-scp-and-sftp.md) | scp and sftp are wrapped so their connections go through Blue Slip's ssh | Accepted |
| [0013](0013-proxyjump-not-wrapped.md) | ProxyJump legs aren't wrapped; setup checks warn about them | Accepted |
| [0014](0014-reused-shared-connections.md) | Sessions over a live shared connection pass without a slip, with ssh's fallback to a fresh login turned off | Accepted |
| [0015](0015-stale-control-sockets.md) | A shared-connection socket that doesn't answer is removed, and the request logs in afresh | Accepted |
| [0016](0016-slip-matching.md) | A slip covers its folder and everything inside it, optionally narrowed to a key and a target | Accepted |
| [0017](0017-slip-lifetime.md) | A slip isn't used up; it lasts 2 minutes by default | Accepted |
| [0018](0018-lodge-command.md) | Agents lodge a slip with `blueslip lodge "<why>"`, and the verb is required | Accepted |
| [0019](0019-agent-hooks.md) | Agent hooks are optional and per agent; Claude Code's lodges slips for matching commands | Accepted |
| [0020](0020-owner-terminal.md) | Requests from the owner's own terminal need no slip, and get no notice or approval limit | Accepted |
| [0021](0021-slip-lifetime-cap.md) | A slip lasts at most 10 minutes | Accepted |
| [0022](0022-modes.md) | Blue Slip has two modes, log-only and enforce, and log-only is the default | Accepted |
| [0023](0023-setup-problems.md) | When Blue Slip can't work properly, enforce mode refuses and log-only mode warns | Accepted |
| [0024](0024-approval-limit.md) | A gated request gets 2 minutes to be approved, and no limit after | Accepted |
| [0025](0025-repeated-refusals.md) | Repeated refusals change the message, and never block | Accepted |
| [0026](0026-exit-codes-and-messages.md) | Blue Slip's refusals have their own exit codes, and say what to do next | Accepted |
| [0027](0027-notifier-app.md) | Notices come from a small app built on the owner's Mac | Accepted |
| [0028](0028-stale-notifier-app.md) | doctor checks that the notifier app matches blueslip's version | Accepted |
| [0029](0029-notice-content.md) | A notice shows the key and where it goes, who asks from where, and why | Accepted |
| [0030](0030-key-names.md) | A key's name comes from its public key file, and the key agent is never asked | Superseded by 0046 |
| [0031](0031-notifier-interface.md) | Each notifier is a complete implementation of one interface, with no fallback between them | Accepted |
| [0032](0032-request-log.md) | Every gated request is logged as a line of JSON in a local file, behind a storage interface | Accepted |
| [0033](0033-stats-and-log.md) | stats and log read the request log and summarise it on the command line | Accepted |
| [0034](0034-install.md) | install shows every change and asks before making it, and touches only the owner's own files | Accepted |
| [0035](0035-agent-hook-install.md) | install offers each agent's hook on its own, through one integration interface | Accepted |
| [0036](0036-uninstall.md) | uninstall undoes what install did, and runs only from the owner's own terminal | Accepted |
| [0037](0037-safe-checked-edits.md) | Changes to other tools' files are checked before they're written, and written safely | Accepted |
| [0038](0038-doctor.md) | doctor checks everything Blue Slip depends on, and says how to fix each problem | Accepted |
| [0039](0039-config.md) | Settings live in one optional TOML file; a broken file fails closed | Accepted |
| [0040](0040-several-key-agents.md) | Several key agents can be guarded at once, each listed with its back-end and socket | Superseded by 0045 |
| [0041](0041-name.md) | The tool is called Blue Slip, and its vocabulary follows the name | Accepted |
| [0042](0042-homebrew-tap.md) | Blue Slip is also offered through a Homebrew tap, with links that survive upgrades | Accepted |
| [0043](0043-storage-interface.md) | Code outside storage knows only the storage interface, including how to show the log | Accepted |
| [0044](0044-secretive-back-end.md) | Blue Slip has a back-end for Secretive | Accepted, not yet implemented |
| [0045](0045-every-supported-agent-by-default.md) | With no list of key agents, every supported agent is guarded at its default socket | Accepted, not yet implemented |
| [0046](0046-key-names-from-the-back-end.md) | A key's name comes from its back-end, which reads the public key file first | Accepted, not yet implemented |
