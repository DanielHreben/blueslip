package wrap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInvokedPath(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "cellar", "blueslip")
	link := filepath.Join(dir, "bin", "blueslip")
	other := filepath.Join(dir, "bin", "other")
	for _, p := range []string{self, other} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // G306: a fake program
			t.Fatal(err)
		}
	}
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(link))
	for arg0, want := range map[string]string{
		link:       link,
		"blueslip": link,
		"other":    self, // on PATH, but not this binary
		"missing":  self,
		other:      self,
	} {
		if got := invokedPath(arg0, self); got != want {
			t.Errorf("%s: %q, want %q", arg0, got, want)
		}
	}
}
