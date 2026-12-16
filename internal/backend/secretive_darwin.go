//go:build darwin

package backend

import "path/filepath"

// secretiveSocket is where Secretive's agent keeps its socket, in its app container.
func secretiveSocket(home string) (string, error) {
	return filepath.Join(home, "Library", "Containers", "com.maxgoedjen.Secretive.SecretAgent", "Data", "socket.ssh"), nil
}
