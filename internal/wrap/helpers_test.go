package wrap

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"testing"
)

// Shared test strings.
const (
	claudeName     = "claude"
	hostName       = "host"
	usrBinSSH      = "/usr/bin/ssh"
	remoteDst      = "b:c"
	ghTarget       = "git@github.com"
	sockVar        = "SSH_AUTH_SOCK"
	keyName        = "work-key"
	outNotGated    = "not-gated"
	outNoReason    = "no-reason"
	outApproved    = "approved"
	outRefused     = "refused-or-locked"
	permFile       = 0o644
	permExecutable = 0o755
	permPrivate    = 0o600
	permDir        = 0o755
	permPrivateDir = 0o700
)

func writeFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, perm); err != nil {
		t.Fatal(err)
	}
}

func mkdirAll(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(path, perm); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// readFile returns a file's contents, or nil if it doesn't exist.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: the tests choose these paths
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return b
}

func readDir(t *testing.T, path string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}
