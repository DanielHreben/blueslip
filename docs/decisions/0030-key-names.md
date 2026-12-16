# 0030. A key's name comes from its public key file, and the key agent is never asked

- Status: Superseded by 0046
- Date: 2026-12-12

## Context

Notices, slips and the log need a short name for a key, such as `work-key`. Fingerprints are exact but nobody
recognises them at a glance. With a key agent, the private key never sits on disk. ssh and ssh-keygen are pointed at a
public key file instead, which tells them which of the agent's keys to use.

## Decision

- For ssh, the key is the first `IdentityFile` that `ssh -G` reports, with `.pub` added if it's missing.
- For signing, it's the file after `-f` (git's `user.signingKey`), or the same name with `.pub` added.
- The name is the comment in that public key file. If the comment is empty, it's the file name without `.pub`. If the
  file can't be read, signing uses the file name, and ssh has no name.
- The key's fingerprint is taken from the same file and kept in the log.
- During a request, Blue Slip never asks the key agent which keys it holds. Only `blueslip doctor` does, to check the
  agent answers (0038).

## Options considered

- **The public key file's comment, else its file name**: the comment is whatever the owner named the key when they made
  it, so the notice matches the name they know. It costs one small file read.
- **Ask the key agent for its keys and their names**: closest to what the agent will use, but it's an extra
  conversation with the agent on every request, and a request would depend on the agent answering one more question.
- **The fingerprint only**: exact, but unreadable in a notice and impossible to type in `--key`.

## Consequences

- `blueslip lodge --key` matches the same name, so the owner and agents use the name shown in notices.
- The name is what the file says, not proof of which key the agent will use. Without `IdentitiesOnly`, ssh may offer
  the agent's other keys too, and the agent's own prompt names the key it actually uses.
- Two keys with the same comment look alike in notices. The log's fingerprint tells them apart.
- When ssh has no readable public key file, the notice's title has no key name, and a slip narrowed by `--key` doesn't
  match.

## Cost if wrong

Low: naming is one small function, and changing it changes only what's displayed and how `--key` matches.
