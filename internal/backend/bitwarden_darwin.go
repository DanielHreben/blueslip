//go:build darwin

package backend

import "path/filepath"

// bitwardenSocket is where the Bitwarden desktop app keeps its agent socket on macOS.
func bitwardenSocket(home string) (string, error) {
	return filepath.Join(home, "Library", "Containers", "com.bitwarden.desktop", "Data", ".bitwarden-ssh-agent.sock"), nil
}
