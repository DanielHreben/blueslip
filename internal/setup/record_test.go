package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecordsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "install.json")
	if recs, err := LoadRecords(path); err != nil || recs != nil {
		t.Fatalf("missing: %v %v", recs, err)
	}
	prev := "ssh -v"
	recs := Add(nil, Record{Kind: KindGit, Target: "core.sshCommand", Value: "/a/ssh", Previous: &prev})
	recs = Add(recs, Record{Kind: KindLink, Target: "/b/ssh", Value: "/a/blueslip"})
	// a later install replaces Blue Slip's own value: the owner's value stays the one to restore
	own := "/a/ssh"
	recs = Add(recs, Record{Kind: KindGit, Target: "core.sshCommand", Value: "/c/ssh", Previous: &own})
	if err := SaveRecords(path, recs); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRecords(path)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	r, ok := Find(got, KindGit, "core.sshCommand")
	if !ok || r.Value != "/c/ssh" || r.Previous == nil || *r.Previous != "ssh -v" {
		t.Fatalf("git record %+v", r)
	}
}

func TestFindMissing(t *testing.T) {
	if _, ok := Find([]Record{{Kind: KindLink, Target: "x"}}, KindHook, "x"); ok {
		t.Error("found a record that isn't there")
	}
}

func TestRecordsErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecords(bad); err == nil {
		t.Error("read a bad record")
	}
	if _, err := LoadRecords(dir); err == nil {
		t.Error("read a folder")
	}
	blocked := filepath.Join(bad, "install.json") // under a file
	if err := SaveRecords(blocked, nil); err == nil {
		t.Error("saved under a file")
	}
	folder := filepath.Join(dir, "folder")
	if err := os.MkdirAll(filepath.Join(folder, "install.json.tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveRecords(filepath.Join(folder, "install.json"), nil); err == nil {
		t.Error("saved over a folder")
	}
	if err := os.MkdirAll(filepath.Join(dir, "taken", "install.json", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveRecords(filepath.Join(dir, "taken", "install.json"), nil); err == nil {
		t.Error("renamed over a folder")
	}
}

func TestAddKeepsOtherChanges(t *testing.T) {
	recs := Add([]Record{{Kind: KindGit, Target: "a"}}, Record{Kind: KindGit, Target: "b"})
	recs = Add(recs, Record{Kind: KindLink, Target: "a"})
	if len(recs) != 3 {
		t.Fatalf("got %+v, want three records", recs)
	}
}

func TestAddPreviousOnReplace(t *testing.T) {
	owner, mine, other := "owner", "mine", "other"
	for _, c := range []struct {
		name string
		r    Record
		want *string
	}{
		{"git, own value", Record{Kind: KindGit, Target: "t", Previous: &mine}, &owner},
		{"git, other value", Record{Kind: KindGit, Target: "t", Previous: &other}, &other},
		{"git, no value", Record{Kind: KindGit, Target: "t"}, nil},
		{"link, own value", Record{Kind: KindLink, Target: "t", Previous: &mine}, &mine},
	} {
		old := Record{Kind: c.r.Kind, Target: "t", Value: mine, Previous: &owner}
		recs := Add([]Record{old}, c.r)
		if len(recs) != 1 {
			t.Fatalf("%s: got %+v, want one record", c.name, recs)
		}
		got := recs[0].Previous
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: previous %v, want %v", c.name, got, c.want)
		}
	}
}
