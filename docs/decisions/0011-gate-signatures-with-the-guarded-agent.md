# 0011. A signing request is gated when it's a signature and the guarded key agent is in use

- Status: Accepted
- Date: 2026-12-12

## Context

git runs its SSH signing program to sign commits and tags (`ssh-keygen -Y sign`). It also runs it to check signatures
and look up who may sign (`-Y verify`, `-Y find-principals`, `-Y check-novalidate`), which never needs a key. When
signing, ssh-keygen loads the public key named by `-f`, and if the key agent in `SSH_AUTH_SOCK` holds that key, it
asks the agent first, even when a private key file sits next to it.

## Decision

Blue Slip gates only `-Y sign`, and only when `SSH_AUTH_SOCK` points at a key agent with a back-end (0003). Every
other call goes straight to the real `ssh-keygen`.

## Options considered

- **Gate signatures while the guarded key agent is in use**: catches every signature that could reach the key agent,
  and checking signatures never needs a slip.
- **Gate only when the key agent holds the key**: fewer slips when signing with a key file, but finding out means
  asking the key agent for its keys on every signature, which may itself raise a prompt while it's locked.
- **Gate every call of the signing program**: also asks for slips to check signatures, for example for
  `git log --show-signature`, which is noise.

## Consequences

- `git log --show-signature`, `git verify-commit` and the like never need a slip.
- Signing with a key file the guarded key agent doesn't hold still needs a slip while `SSH_AUTH_SOCK` points at that
  agent.

## Cost if wrong

Low: the check sits in one place, and a wrong answer at worst asks for a slip needlessly or lets a signature reach
the key agent's own prompt (0001).
