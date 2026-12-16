# 0044. Blue Slip has a back-end for Secretive

- Status: Accepted, not yet implemented
- Date: 2026-12-16

## Context

Secretive is a macOS key agent that keeps keys in the Secure Enclave. It speaks the standard SSH agent protocol over a
socket in its app container, `~/Library/Containers/com.maxgoedjen.Secretive.SecretAgent/Data/socket.ssh`. A key made
with "Require authentication" asks for Touch ID or the password on each use. A key made without it signs without
asking, and Secretive only notifies afterwards.

Secretive also writes each key's public file into its container (`.../Data/PublicKeys/`), and its users often point
`IdentityFile` or git's `user.signingKey` there. macOS can refuse other programs access to an app's container. And
the comment in a Secretive public key is its Key Attribution, not the Name the owner gave it. How such keys are named
is 0046.

## Decision

- Blue Slip has a back-end named `secretive`, on the shared standard-protocol code (0004), with the socket above as its
  default on macOS. It has no default elsewhere: Secretive runs only on macOS.
- Requests to Secretive are gated like any other guarded agent's (0010, 0011), whether or not its keys ask for
  authentication. For a key that doesn't, the slip and Blue Slip's notice are the only check before the key is used.
- Secretive's back-end names keys as 0046 sets out.
- doctor warns when the public key file for git's `user.signingKey` can't be read, and says how to fix it: copy it into
  `~/.ssh` and point the setting there, or let the app that runs git access other apps' data.

## Options considered

- **A back-end on the shared protocol code, plus a warning about unreadable public keys**: the protocol needs no new
  code (0004), and owners learn why a notice shows no key name.
- **The same back-end without the warning**: less work, but an owner whose signing key's file can't be read sees
  notices without a key name and isn't told why.
- **No Secretive back-end**: Secretive users stay unguarded, and the README keeps listing Secretive as not covered.

## Consequences

- Secretive users are guarded without writing a config (0045).
- Keys without "Require authentication" get no prompt from Secretive. Blue Slip's approval limit (0024) still applies,
  and such requests are approved as soon as ssh logs in or ssh-keygen finishes.
- doctor can check the signing key's file, which it knows from git's config. It can't check every `IdentityFile`,
  which depends on the host, so the README covers those (0046).

## Cost if wrong

Low: the back-end is a name, a socket path and its naming (0046), and the warning is one doctor check.
