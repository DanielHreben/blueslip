package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testOptions(t *testing.T) Options {
	t.Helper()
	dir := t.TempDir()
	return Options{Reasons: filepath.Join(dir, "reasons"), Log: filepath.Join(dir, "logs", "requests.jsonl")}
}

func TestOpenAndChecks(t *testing.T) {
	o := testOptions(t)
	s, err := Open(Default, o)
	if err != nil {
		t.Fatal(err)
	}
	if cs := s.Checks(); len(cs) != 1 || !cs[0].OK || !strings.Contains(cs[0].Detail, o.Log) {
		t.Fatalf("checks: %+v", cs)
	}
	if err := os.RemoveAll(o.Reasons); err != nil {
		t.Fatal(err)
	}
	if cs := s.Checks(); cs[0].OK || !strings.Contains(cs[0].Fix, "writable") {
		t.Fatalf("checks without the folder: %+v", cs)
	}
}

func TestOpenFails(t *testing.T) {
	o := testOptions(t)
	if err := os.WriteFile(filepath.Dir(o.Reasons)+"/reasons", nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	if _, err := Open(Default, o); err == nil {
		t.Fatal("opened a store whose folder can't be made")
	}
	if _, err := Open("sqlite", testOptions(t)); err == nil {
		t.Fatal("opened an unknown store")
	}
}
