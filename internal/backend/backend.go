// Package backend talks to the key agent that guards the keys.
package backend

import "context"

// Backend is a key agent Blue Slip knows about.
type Backend interface {
	Name() string
	// Owns reports whether socket is this back-end's agent socket.
	Owns(socket string) bool
	// KeyName returns the agent's name (comment) for the key, or "".
	KeyName(ctx context.Context, fingerprint string) (string, error)
	// Health lists the agent's key names, or fails if it doesn't answer.
	Health(ctx context.Context) ([]string, error)
}
