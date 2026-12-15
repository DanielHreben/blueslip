# Claude Code hook (optional)

Lodges a slip automatically before Claude Code runs a Bash command that matches the hook patterns (by default
`git push|commit|fetch|pull`, `ssh`, `rsync`; set `hook_patterns` in the config to change them). The reason is the
command's description, or its first 80 characters, for Claude's working folder and for every folder the command
`cd`s into (`cd ../site && git push`). Other commands lodge nothing, so anything else that reaches the
key agent is refused (in enforce mode) without a prompt.

The hook never blocks Claude Code: it always exits 0 and prints nothing on stdout.

`blueslip install` offers to add it to `~/.claude/settings.json` when it finds `~/.claude`, and `blueslip uninstall`
removes it. Either changes only the hook's own entry, and refuses, saying what to change by hand, if the file isn't
JSON it can read or changes while it's being edited. `blueslip doctor` says whether the hook is installed.

To add it by hand, put this in the `"hooks"` → `"PreToolUse"` list of `~/.claude/settings.json`:

```json
{
  "matcher": "Bash",
  "hooks": [{ "type": "command", "command": "~/.local/bin/blueslip hook claude-code" }]
}
```

with `~` written out as your home folder.
