# 0016. A slip covers its folder and everything inside it, optionally narrowed to a key and a target

- Status: Accepted
- Date: 2026-12-12

## Context

A slip has to be matched to the requests it was lodged for, but the two sides don't know about each other. An agent
lodges a slip from a shell, then runs git or ssh, which may run from a subfolder, and git itself decides which host
to connect to and which key to sign with.

## Decision

A slip belongs to a folder: the top of the git repository it was lodged in, the working folder outside a repository,
or the folder given with `--repo`. A request matches a slip when it comes from that folder or one inside it, and,
where the slip names a key (`--key`) or a target (`--to`), those match too. A target matches a host as ssh resolves
it or as it was typed. When several slips match, the newest wins.

## Options considered

- **Folder, optionally narrowed by key and target**: an agent can lodge one slip for "push this repo" without knowing
  which host git will use, and narrow it when it does know.
- **The exact command**: closest to the reason, but agents rarely know the exact ssh or ssh-keygen command git will
  run.
- **The agent's session**: matches who really asked, but Blue Slip has no reliable way to tell one agent session from
  another.
- **Anywhere**: simplest, but one slip would cover every agent in every folder.

## Consequences

- Agents working in the same folder share each other's slips.
- A slip lodged in a repository covers its subfolders but not another repository, even one next to it. A slip lodged
  in a folder that isn't a repository covers every repository inside it.
- An agent that changes folder before pushing (`cd ../site && git push`) needs a slip for that folder.

## Cost if wrong

Medium: matching decides what a slip means. Loosening it lets slips cover more than intended, and tightening it means
more refusals and new instructions for agents.
