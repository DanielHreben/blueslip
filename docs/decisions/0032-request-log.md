# 0032. Every gated request is logged as a line of JSON in a local file, behind a storage interface

- Status: Accepted
- Date: 2026-12-13

## Context

Blue Slip measures prompts as well as cutting them down (0001). The owner needs a record of who asked for which key,
why, and what happened. `blueslip stats` and the notice's Show log button read that record. Several requests can run at
once, from different agents. Where and how the record is kept may change: a database, the system's own log, or a
collector shared across machines.

## Decision

- **Behind an interface**: everything that writes or reads the log goes through one storage interface (`Store`: append
  an entry, read entries since a time). The gate, the escalation count, `stats` and `log` never know it's a file. The
  same interface keeps slips. Changing where or how the log is kept means a new implementation, and the code that uses
  it doesn't change.
- **What**: every request that reaches the gate gets one line, whatever its outcome, including requests that aren't
  gated, go over a reused connection or come from the owner's terminal. Each line records:
  - the time, mode and outcome;
  - the key, its fingerprint and the target;
  - the app, the names of its parent processes and the folder;
  - the command, up to 300 characters;
  - the slip's reason and ID;
  - how long the approval took, and the exit code.

  Calls that never reach the gate aren't logged: `ssh -V`, `ssh-keygen` other than `-Y sign`, and ssh with no host.
- **Format, today's implementation**: JSON lines. Each line goes in with a single write to a file opened for appending,
  so requests running at the same time don't mix their lines.
- **Where**: `~/Library/Logs/blueslip/requests.jsonl` on macOS, and `$XDG_STATE_HOME/blueslip/requests.jsonl`
  elsewhere. The folder is readable only by the owner (0700), and so is the file (0600).
- **Size**: at 10 MiB the log moves to `requests.jsonl.1`, replacing the one before. One old file is kept.
- The log never leaves the machine. A log that can't be written is a warning, never a refusal.

## Options considered

- **Storage behind an interface**: the format and place can change, or a fake can stand in for tests, without touching
  the gate.
- **Code that reads and writes the file directly**: one layer fewer, but every change to the format or place spreads
  through the gate, stats and the hook.
- For today's implementation:
  - **JSON lines in a plain file**: other tools can read and add to it, it opens in a text editor, and it needs no
    database.
  - **SQLite**: easy to query, but it needs either cgo or another dependency, and it can't be read with `grep` or a text
    editor.
  - **macOS's system log**: rotation is handled by the system, but it's hard to read back for stats, and it's
    macOS-only.
  - **Plain text lines**: easy to read, but stats would have to parse prose.

## Consequences

- Three places still know the log is a file: the notice's Show log opens its path, `blueslip doctor` prints the path,
  and `env.go` builds the file store directly.
- The log holds reasons, commands, folders and host names. That's private, but it isn't secret.
- Agents run as the owner, so they can read and edit the log. It's a record, not evidence (0001).
- Rotation drops older history: at most about 20 MiB is kept. The size limit isn't a setting.
- `blueslip stats` and `blueslip log` read both files (next record).

## Cost if wrong

Low: the format is one struct and one implementation of the interface.
