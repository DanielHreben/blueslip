//go:build darwin

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useOpenCommand makes Show run cmd, with the log's path last, instead of opening TextEdit.
func useOpenCommand(t *testing.T, cmd ...string) {
	t.Helper()
	old := openCommand
	t.Cleanup(func() { openCommand = old })
	openCommand = cmd
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a path inside the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestShowOpensTheLog(t *testing.T) {
	dir := t.TempDir()
	f, err := NewFiles(filepath.Join(dir, "reasons"), filepath.Join(dir, "logs", "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	opened := filepath.Join(dir, "opened")
	useOpenCommand(t, "/bin/sh", "-c", `printf %s "$1" > "$0"`, opened) // writes the path it was given
	if err := f.Show(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, opened); got != f.log {
		t.Fatalf("opened %q, want %q", got, f.log)
	}
	if _, err := os.Stat(f.log); err != nil {
		t.Errorf("the empty log wasn't made: %v", err)
	}
	useOpenCommand(t, "/bin/sh", "-c", "echo no TextEdit >&2; exit 1")
	if err := f.Show(); err == nil || !strings.Contains(err.Error(), "no TextEdit") {
		t.Fatalf("open error: %v", err)
	}
	f.log = filepath.Join(dir, "missing", "requests.jsonl")
	if err := f.Show(); err == nil {
		t.Fatal("no error when the log can't be made")
	}
}
