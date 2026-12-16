//go:build !darwin

package backend

import "errors"

// secretiveSocket has no default here: Secretive runs only on macOS (decision 0044).
func secretiveSocket(string) (string, error) {
	return "", errors.New("secretive runs only on macOS: set socket in the config's [[key_agent]] to use another agent")
}
