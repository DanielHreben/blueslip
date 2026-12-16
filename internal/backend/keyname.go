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
	pub, comment, ok := readPub(path)
	if !ok {
		return Key{}, false
	}
	if comment == "" {
		comment = baseName(path)
	}
	return Key{Name: comment, Fingerprint: ssh.FingerprintSHA256(pub)}, true
}

// readPub reads a public key file in authorized_keys form, with its comment.
func readPub(path string) (ssh.PublicKey, string, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: reading the key file the request names is the point
	if err != nil {
		return nil, "", false
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return nil, "", false
	}
	return pub, comment, true
}

// baseName is a key file's name without .pub.
func baseName(path string) string { return strings.TrimSuffix(filepath.Base(path), ".pub") }

// firstFile is the key from the first of files that FromFile can read.
func firstFile(files []string) (Key, bool) {
	for _, f := range files {
		if k, ok := FromFile(f); ok {
			return k, true
		}
	}
	return Key{}, false
}
