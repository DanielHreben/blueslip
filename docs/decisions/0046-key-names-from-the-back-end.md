# 0046. A key's name comes from its back-end, which reads the public key file first

- Status: Accepted, not yet implemented
- Date: 2026-12-16

## Context

0030 names a key from the public key file a request points at: its comment, else its file name. That suits Bitwarden,
whose owners keep the public files in `~/.ssh` and write the key's name as the comment.

Secretive (0044) is different:
- Each key has a **Name**, shown in Secretive's window, that never leaves Secretive. The comment in its public key, and
  in its agent's answer, is the key's **Key Attribution**, which Secretive describes as usually an email address and
  which is often the same for every key.
- Secretive writes the public files into its app container, named by an id, and macOS may refuse other programs access
  to that folder.

So the comment is a poor name for a Secretive key, and the file may be unreadable.

## Decision

Naming moves behind the back-end interface: given the public key file a request points at (as 0030 finds it: the first
`IdentityFile` from `ssh -G`, or the file after ssh-keygen's `-f`), the back-end returns the key's name and its
fingerprint.

- **Standard back-ends, such as Bitwarden**, keep 0030's rule: the file's comment; if it's empty, the file name without
  `.pub`; if the file can't be read, signing uses the file name and ssh has no name. They never ask the key agent.
- **Secretive** tries, in order:
  1. the file, when it's readable and outside Secretive's container: its **file name** without `.pub`, since the
     comment is only the attribution;
  2. the file, when it's inside the container and readable: its comment, since the file name there is an id;
  3. when the file can't be read, its key agent: if it holds one key, that key's attribution; if it holds several and
     their attributions differ, nothing can tell which one ssh will offer, so this step gives up;
  4. otherwise, "a Secretive key".

  The fingerprint comes from the file, or from the agent's key in step 3, and is empty otherwise.
- The README offers Secretive users two optional steps, and explains why they're needed: a key's Name never leaves
  Secretive, the comment in its public key is the attribution, and its public files may be unreadable. Without either
  step, a notice may show only "a Secretive key", and `blueslip lodge --key` can't pick the key out. For each step it
  gives the downsides:
  - **Copy each key's public file into `~/.ssh`, named after the key**, and point `IdentityFile` and
    `user.signingKey` at the copies. Notices then show the names chosen. Downsides: each new key needs its own copy,
    and a key renamed in Secretive keeps the old name until its copy is renamed too. Public keys aren't secret, so the
    copies expose nothing.
  - **Let the app that runs ssh access other apps' data** in System Settings, such as the terminal or the coding
    agent, so Secretive's own files can be read. Downsides: the permission covers every app's data, not only
    Secretive's, which is a lot to give a coding agent. It must be given to each app that runs ssh. And it shows each
    key's attribution, not its Name, which tells keys apart only if their attributions differ, for example when each
    is set to the key's name.

## Options considered

- **Each back-end names its keys, starting from the file**: Bitwarden's behaviour doesn't change, and Secretive gets the
  best name each setup allows.
- **One rule for all back-ends (0030)**: simplest, but a Secretive notice shows the attribution, which doesn't tell the
  keys apart, or no name at all.
- **Always ask the key agent for names**: the same answer as the file's comment, so no better for Secretive, and every
  request would wait on the agent, which for Bitwarden may raise a prompt while it's locked.

## Consequences

- Secretive users who copy their public files into `~/.ssh` see the names they chose in notices, and use them with
  `blueslip lodge --key`. Those who give access to other apps' data see the attributions instead.
- With Secretive, a request may ask the key agent for its keys, but only when the public file can't be read. Listing
  keys never asks for Touch ID, and the answer comes at once.
- The same Secretive key can be named differently depending on where its public file sits. The log's fingerprint, when
  known, ties them together.
- A key named "a Secretive key" can't be picked out by `--key`.

## Cost if wrong

Low: each back-end's naming is one function, and changing it changes only what's displayed and how `--key` matches.
