# 0001. Blue Slip is not a security boundary

- Status: Accepted
- Date: 2026-12-12

## Context

AI coding agents use the owner's SSH keys all day, for pushes, signed commits and ssh sessions. The key agent asks
for approval each time, but its prompt names only the program, the key and the operation. It doesn't say which agent
is asking, from which folder, for which command, or why. With that little to go on, the owner approves by reflex, and
the prompt stops protecting anything.

## Decision

Blue Slip solves the problem of prompts the owner can't judge:

- a request with no stated reason never reaches the key agent, so it raises no prompt;
- every prompt that does appear comes with a notice saying who is asking, for what and why;
- every request is logged, so the prompts can be counted and reviewed.

Blue Slip doesn't solve the problem of code running as the user that is set on reaching a key. Such code can state a
fake reason, fake a notice, or go around Blue Slip to the real `ssh` or the key agent's socket. That is left to the
key agent's own prompt, which names the program asking and which nothing running as the user can fake.

## Options considered

- **Not a boundary**: fixes the everyday problem with an ordinary program running as the user, and keeps the key
  agent's prompt as the thing to trust.
- **A boundary**: would need privilege separation (a separate user, or a privileged helper that owns the key agent's
  socket). That makes a far larger tool, against a threat the key agent's prompt already covers.

## Consequences

- The owner's rule: approve a prompt only when a notice came first and the prompt names `ssh` or `ssh-keygen`.
  Anything else is going around Blue Slip, so refuse it.
- Code that goes around Blue Slip still meets the key agent's prompt, just without a notice.
- Blue Slip needs no admin rights, so it can be installed and removed like any user tool. How it is packaged is free
  to change.

## Cost if wrong

High to change: a real boundary is a different design, not an addition to this one. Nothing here gets in the way of
putting such a design in front of the key agent later.
