//go:build !darwin

package backend

import "errors"

// bitwardenSocket has no default on this platform yet (decision 0006).
func bitwardenSocket(string) (string, error) {
	return "", errors.New("bitwarden has no default socket on this platform yet: set socket in the config's [[key_agent]]")
}
