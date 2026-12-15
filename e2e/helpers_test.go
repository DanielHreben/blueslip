package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const (
	dirMode  = 0o750
	fileMode = 0o600
)

// repoRoot is the module's root folder.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("can't find the test's source file")
	}
	return filepath.Dir(filepath.Dir(file))
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, dirMode); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	//nolint:gosec // path is built by the calling test inside its own temp dir
	if err := os.WriteFile(path, data, fileMode); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
