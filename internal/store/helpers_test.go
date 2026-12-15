package store

import (
	"os"
	"testing"
	"time"
)

func mustPut(t *testing.T, f *Files, r *Reason) {
	t.Helper()
	if err := f.PutReason(*r); err != nil {
		t.Fatal(err)
	}
}

func mustAppend(t *testing.T, f *Files, e *Entry) {
	t.Helper()
	if err := f.Append(*e); err != nil {
		t.Fatal(err)
	}
}

func mustMatch(t *testing.T, f *Files, folder, key, target string, now time.Time) *Reason {
	t.Helper()
	got, err := f.MatchReason(folder, key, target, now)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func mustChmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func mustStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func mustOpen(t *testing.T, path string) *os.File {
	t.Helper()
	fh, err := os.Open(path) //nolint:gosec // G304: a path inside the test's own temp folder
	if err != nil {
		t.Fatal(err)
	}
	return fh
}
