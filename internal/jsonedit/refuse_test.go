package jsonedit

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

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

// wantRefused fails the test unless err is a refusal naming path and saying want.
func wantRefused(t *testing.T, err error, path, want string) {
	t.Helper()
	var r *RefusedError
	if !errors.As(err, &r) || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), path) {
		t.Fatalf("got %v, want a refusal saying %q", err, want)
	}
}

func TestEditFullDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, settings, 0o600)
	big := func(root *Value) (bool, error) {
		root.Set("hook", Str(strings.Repeat("x", 2*diskLimit)))
		return true, nil
	}
	fullDisk(t)
	_, err := Edit(path, big, stripHook)
	wantRefused(t, err, path, "can't write next to it")
	if readString(t, path) != settings {
		t.Error("the file changed")
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("left files behind: %v %v", entries, err)
	}
}

func TestEditRefusesBrokenNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, settings, 0o600)
	broken := func(root *Value) (bool, error) {
		root.Set("hook", &Value{Kind: KindLiteral, Literal: "not json"})
		return true, nil
	}
	_, err := Edit(path, broken, stripHook)
	wantRefused(t, err, path, "the new file isn't JSON")
	if readString(t, path) != settings {
		t.Error("the file changed")
	}
}

// lockFolder is stripHook that, the first time it runs, sets the folder's
// mode: the folder changes after the new file is written and before the swap.
func lockFolder(t *testing.T, dir string, mode os.FileMode) Strip {
	t.Helper()
	locked := false
	return func(root *Value) {
		if !locked {
			locked = true
			if err := os.Chmod(dir, mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302: restores the folder
					t.Error(err)
				}
			})
		}
		stripHook(root)
	}
}

func TestEditFolderLockedMidEdit(t *testing.T) {
	for _, c := range []struct {
		mode os.FileMode
		want string
	}{
		{0o600, "can't read it"},    // can't look inside: the file can't be read again
		{0o500, "can't replace it"}, // read-only: the new file can't be swapped in
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		write(t, path, settings, 0o600)
		_, err := Edit(path, addHook, lockFolder(t, dir, c.mode))
		wantRefused(t, err, path, c.want)
		if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // G302: opens the folder to check the file
			t.Fatal(err)
		}
		if readString(t, path) != settings {
			t.Errorf("%o: the file changed", c.mode)
		}
	}
}

func TestElems(t *testing.T) {
	v, err := Parse([]byte(`{"list": [1, 2], "one": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Get("list").Elems()) != 2 || v.Get("one").Elems() != nil || v.Get("missing").Elems() != nil {
		t.Error("Elems")
	}
}
