package store

import (
	"os"
	"os/signal"
	"strings"
	"syscall"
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

// diskLimit is where fullDisk stops writes: well past anything else the test
// process writes, so only the test's own big write fails.
const diskLimit = 4 << 20

// fullDisk makes any write past diskLimit bytes into a file fail, as on a
// full disk, until the test ends.
func fullDisk(t *testing.T) {
	t.Helper()
	var old syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ) // the write should fail, not stop the test
	limit := old
	limit.Cur = diskLimit
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &old); err != nil {
			t.Error(err)
		}
		signal.Reset(syscall.SIGXFSZ)
	})
}

// wantErr fails the test unless err says want.
func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want an error saying %q", err, want)
	}
}
