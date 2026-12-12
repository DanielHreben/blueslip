# 0019. Agent hooks are optional and per agent; Claude Code's lodges slips for matching commands

- Status: Accepted
- Date: 2026-12-12

## Context

Lodging a slip before every push is a step agents forget, and each time it costs a refusal and a retry. Some agents
can run a program before each tool call. Claude Code's `PreToolUse` hook passes it the command and Claude's own
one-line description of it.

## Decision

Blue Slip's core knows nothing about particular agents. Hooks for individual agents are optional and kept apart from
the core. Claude Code's is the only one so far: `blueslip hook claude-code`.

Before Claude Code runs a shell command, the hook lodges a slip if the command matches a list of patterns. By default
the list is `git push`, `commit`, `fetch` or `pull`, `ssh`, and `rsync`; it is set with `hook_patterns`. The reason
is Claude's description of the command, or failing that its first 80 characters. The slip covers Claude's working
folder and every folder the command `cd`s into, for any key and target. The hook never blocks Claude Code: it always
exits 0 and prints nothing.

## Options considered

- **An optional hook per agent, filtered by patterns**: Claude Code rarely needs to lodge by hand, and anything
  outside the list that reaches the key agent is still refused in enforce mode.
- **Lodge for every shell command**: Claude Code would never be refused, but anything it runs, such as a script or a
  build, could reach the key agent unchallenged.
- **No hooks, agents always lodge themselves**: one way for every agent, but more refusals and retries.

## Consequences

- Claude Code's reasons are Claude's own descriptions, as honest as Claude is (0001).
- Commands outside the default list that use a key need a slip lodged by hand: for example `scp`, `sftp`,
  `git clone`, `git -C <dir> push`, and signing during `git rebase`, `git merge` or `git tag`.
- The hook finds folders by reading `cd` in the command text, so folders reached another way, such as `git -C`,
  `pushd` or a script, aren't covered.
- Other agents need a hook of their own, or lodge slips themselves.

## Cost if wrong

Low: the hook is separate from the core, and the patterns are a setting.
