# Claude Code hook (optional)

Lodges a slip automatically before Claude Code runs a Bash command that matches the hook patterns (by default
`git push|commit|fetch|pull`, `ssh`, `rsync`; set `hook_patterns` in the config to change them). The reason is the
command's description, or its first 80 characters, for Claude's working folder and for every folder the command
`cd`s into (`cd ../site && git push`). Other commands lodge nothing, so anything else that reaches the
key agent is refused (in enforce mode) without a prompt.

The hook never blocks Claude Code: it always exits 0 and prints nothing on stdout.

Add to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [{ "type": "command", "command": "blueslip hook claude-code" }]
      }
    ]
  }
}
```
