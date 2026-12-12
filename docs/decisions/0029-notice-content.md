# 0029. A notice shows the key and where it goes, who asks from where, and why

- Status: Accepted
- Date: 2026-12-12

## Context

A notice comes just before the key agent's prompt, and the owner has a few seconds to decide whether to approve it.
macOS shows a title, a subtitle and a few lines of body, and cuts off the rest. So the notice has to answer, in that
order: which key and where it goes, who is asking and from where, and why.

## Decision

- **Title**: the key's name, an arrow, and the target: `work-key → server.example.com`. For ssh the target is the host
  ssh will actually connect to (`HostName` from `ssh -G`), not the alias typed. For signing it's `commit signature`.
- **Subtitle**: the app and the folder: `claude · webapp`. The app is the nearest known agent or terminal app among the
  request's parent processes, or `unknown`. The folder is shown by its name only. For a worktree under
  `<repo>/.claude/worktrees/` it's shown as repo and worktree name: `webapp/fix-login`.
- **Body**: the slip's reason, or `(no slip lodged)`, then the command, cut to 120 characters. For signing the command
  is the git command that asked for the signature.

## Options considered

- **Key and target first, then who and where, then why**: the title matches what the agent's prompt asks about, so the
  two can be compared at a glance.
- **The reason in the title**: it's what the owner most wants to read, but it's free text of any length and gets cut,
  and it's the agent's word, not a fact.
- **Full paths and the full command**: exact, but macOS cuts them off, and the part that matters is often at the end.
- **The host alias as typed**: friendlier, but an alias can point anywhere; the resolved host is where the key is
  actually used.

## Consequences

- The reason is shown as the agent wrote it. A misleading reason looks the same as an honest one (0001).
- In log-only mode, a notice saying `(no slip lodged)` marks a request enforce mode would refuse.
- For ssh started by git, the command shown is ssh's own, such as `git-receive-pack 'org/repo.git'`. It names the
  repository but not the git command.
- The log keeps the full folder and up to 300 characters of the command.
- Which apps count as agents or terminals is a setting (`agent_apps`, `terminal_apps`).
- Key names are the next record.

## Cost if wrong

Low: the layout lives in one function.
