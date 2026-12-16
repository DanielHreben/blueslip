// Package backend talks to the key agents that guard the keys.
package backend

import (
	"context"
	"fmt"
	"slices"
)

// Backend is one key agent Blue Slip guards, at one socket.
type Backend interface {
	// Name is the back-end's kind, such as "bitwarden".
	Name() string
	// Socket is the agent's socket.
	Socket() string
	// Owns reports whether socket is this agent's socket.
	Owns(socket string) bool
	// Health lists the agent's key names, or fails if it doesn't answer.
	Health(ctx context.Context) ([]string, error)
	// KeyName names the key a request will use, given its public key files in the
	// order to try them (decision 0046). It's false when the back-end can't name it,
	// and the caller falls back on its own rule.
	KeyName(ctx context.Context, files []string) (Key, bool)
}

// Kind is a kind of key agent that can be listed in the config.
type Kind struct {
	// Name is how the config names it.
	Name string
	// DefaultSocket is where the agent's socket is when the config doesn't say,
	// given the owner's home folder. It fails where the kind has no default.
	DefaultSocket func(home string) (string, error)
	// New returns the back-end for the agent at socket.
	New func(socket string) Backend
}

// Kinds lists the kinds of key agent Blue Slip has a back-end for.
func Kinds() []Kind {
	return []Kind{bitwardenKind(), secretiveKind()}
}

// Names lists the kinds' names.
func Names() []string {
	ks := Kinds()
	names := make([]string, 0, len(ks))
	for i := range ks {
		names = append(names, ks[i].Name)
	}
	return names
}

// Lookup finds a kind by name.
func Lookup(name string) (Kind, bool) { return findKind(Kinds(), name) }

func findKind(kinds []Kind, name string) (Kind, bool) {
	i := slices.IndexFunc(kinds, func(k Kind) bool { return k.Name == name })
	if i < 0 {
		return Kind{}, false
	}
	return kinds[i], true
}

// Open returns the back-end for a kind named in the config, at socket, or at
// the kind's default socket when socket is empty.
func Open(name, socket, home string) (Backend, error) { return openKind(Kinds(), name, socket, home) }

func openKind(kinds []Kind, name, socket, home string) (Backend, error) {
	k, ok := findKind(kinds, name)
	if !ok {
		return nil, fmt.Errorf("unknown back-end %q", name)
	}
	if socket == "" {
		s, err := k.DefaultSocket(home)
		if err != nil {
			return nil, err
		}
		socket = s
	}
	return k.New(socket), nil
}

// OpenDefaults returns a back-end for every kind at its default socket, leaving out
// kinds with no default on this platform: what's guarded when the config lists no
// key agents (decision 0045).
func OpenDefaults(home string) []Backend { return defaultsOf(Kinds(), home) }

func defaultsOf(kinds []Kind, home string) []Backend {
	out := make([]Backend, 0, len(kinds))
	for _, k := range kinds {
		if s, err := k.DefaultSocket(home); err == nil {
			out = append(out, k.New(s))
		}
	}
	return out
}
