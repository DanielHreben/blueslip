//go:build darwin

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestShowOpensTheLog(t *testing.T) {
	dir := t.TempDir()
	f, err := NewFiles(filepath.Join(dir, "reasons"), filepath.Join(dir, "logs", "requests.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var opened string
	old := openLog
	t.Cleanup(func() { openLog = old })
	openLog = func(p string) error { opened = p; return nil }
	if err := f.Show(); err != nil || opened != f.log {
		t.Fatalf("opened %q, %v", opened, err)
	}
	if _, err := os.Stat(f.log); err != nil {
		t.Errorf("the empty log wasn't made: %v", err)
	}
	openLog = func(string) error { return errors.New("no TextEdit") }
	if err := f.Show(); err == nil {
		t.Fatal("open error swallowed")
	}
	f.log = filepath.Join(dir, "missing", "requests.jsonl")
	if err := f.Show(); err == nil {
		t.Fatal("no error when the log can't be made")
	}
}
