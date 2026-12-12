# 0007. Blue Slip is written in Go

- Status: Accepted
- Date: 2026-12-12

## Context

Blue Slip runs on every `ssh` call, so it must start in milliseconds when no key is involved. It speaks the SSH agent
protocol, looks up processes through operating-system calls, and should be easy to install and to build for other
platforms later (0005).

## Decision

Blue Slip is written in Go. Where a native macOS interface can't be reached from Go, as with posting notifications, a
small piece of Objective-C is called from Go through cgo.

## Options considered

- **Go**: starts fast, builds to a single file with no runtime to install, has a maintained SSH agent library
  (`golang.org/x/crypto/ssh/agent`), and builds for other platforms easily.
- **Rust**: just as fast and self-contained, but slower to write, with no SSH agent library as standard as Go's.
- **Swift**: easiest access to macOS interfaces, but ties Blue Slip to macOS, against 0005.
- **A shell or Python script**: quick to write, but slow to start on every `ssh` call, depends on an installed
  interpreter, and is harder to test.

## Consequences

- Anyone building Blue Slip needs Go; on macOS, the notifier also needs a C compiler for its Objective-C part.
- Most of the code builds and tests the same on every platform.

## Cost if wrong

High: changing language means a rewrite.
