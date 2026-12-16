package backend

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Key is how a request's key is shown and logged: its name and its SHA256 fingerprint.
type Key struct{ Name, Fingerprint string }

// FromFile reads a public key file in authorized_keys form. The name is its comment, or
// the file name without .pub when the comment is empty (decision 0046). The bool is
// false when the file can't be read or isn't a public key.
func FromFile(path string) (Key, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: reading the key file the request names is the point
	if err != nil {
		return Key{}, false
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return Key{}, false
	}
	if comment == "" {
		comment = strings.TrimSuffix(filepath.Base(path), ".pub")
	}
	return Key{Name: comment, Fingerprint: ssh.FingerprintSHA256(pub)}, true
}

// firstFile is the key from the first of files that FromFile can read.
func firstFile(files []string) (Key, bool) {
	for _, f := range files {
		if k, ok := FromFile(f); ok {
			return k, true
		}
	}
	return Key{}, false
}
