//go:build darwin

package procinfo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestAncestorsSelf(t *testing.T) {
	anc, err := New().Ancestors(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if len(anc) < 2 {
		t.Fatalf("too few ancestors: %+v", anc)
	}
	if anc[0].PID != os.Getpid() || anc[0].Name == "" {
		t.Errorf("first = %+v", anc[0])
	}
	if anc[len(anc)-1].PID != 1 {
		t.Errorf("last = %+v, want pid 1", anc[len(anc)-1])
	}
	if len(anc[0].Args) == 0 {
		t.Error("no args for self")
	}
}

// fakeKinfo answers for the processes in parents (pid to parent pid) and fails for any other.
func fakeKinfo(parents map[int]int32) func(int) (*unix.KinfoProc, error) {
	return func(pid int) (*unix.KinfoProc, error) {
		ppid, ok := parents[pid]
		if !ok {
			return nil, errors.New("no such process")
		}
		kp := &unix.KinfoProc{}
		copy(kp.Proc.P_comm[:], "proc")
		kp.Eproc.Ppid = ppid
		return kp, nil
	}
}

func TestAncestorsStopsWhereLookupsFail(t *testing.T) {
	d := darwin{kinfo: fakeKinfo(map[int]int32{50: 40})}
	anc, err := d.Ancestors(50)
	if err != nil || len(anc) != 1 || anc[0].PID != 50 || anc[0].Name != "proc" {
		t.Fatalf("got %+v, %v", anc, err)
	}
	if _, err := d.Ancestors(40); err == nil {
		t.Fatal("no error for a missing process")
	}
}

func TestAncestorsStopsAtPIDZero(t *testing.T) {
	d := darwin{kinfo: fakeKinfo(map[int]int32{50: 0, 0: 0})}
	anc, err := d.Ancestors(50)
	if err != nil || len(anc) != 1 || anc[0].PID != 50 {
		t.Fatalf("got %+v, %v", anc, err)
	}
	if anc, err := d.Ancestors(0); err != nil || anc != nil {
		t.Fatalf("pid 0: got %+v, %v", anc, err)
	}
}

func TestAncestorsNames(t *testing.T) {
	for _, name := range []string{"", "seventeen-letters"} {
		d := darwin{kinfo: func(int) (*unix.KinfoProc, error) {
			kp := &unix.KinfoProc{}
			copy(kp.Proc.P_comm[:], name)
			return kp, nil
		}}
		anc, err := d.Ancestors(50)
		if err != nil || len(anc) != 1 || anc[0].Name != name {
			t.Errorf("%q: got %+v, %v", name, anc, err)
		}
	}
}

func TestArgsOfMissingProcess(t *testing.T) {
	if a := args(-5); a != nil {
		t.Fatalf("got %q", a)
	}
}

// procargs lays out kern.procargs2: argc, then the exec path and the arguments, each ending in a NUL.
func procargs(argc byte, rest string) []byte {
	return append([]byte{argc, 0, 0, 0}, rest...)
}

func TestParseArgs(t *testing.T) {
	cases := []struct {
		raw  []byte
		want string
	}{
		{[]byte{1, 0}, ""},
		{procargs(1, "/bin/exec-path-only"), ""},
		{procargs(2, "/bin/ssh\x00\x00\x00ssh\x00host\x00HOME=/h\x00"), "ssh|host"},
		{procargs(3, "/bin/ssh\x00ssh\x00host"), "ssh|host"},
		{procargs(3, "/bin/ssh\x00ssh\x00-v\x00"), "ssh|-v"},
		{procargs(1, "/bin/ssh\x00\x00"), ""},
		{procargs(1, "\x00ssh\x00"), "ssh"},
		{procargs(3, "/bin/x\x00a\x00\x00b\x00"), "a||b"},
	}
	for _, c := range cases {
		if got := strings.Join(parseArgs(c.raw), "|"); got != c.want {
			t.Errorf("%q: got %q want %q", c.raw, got, c.want)
		}
	}
}

func TestCanOpen(t *testing.T) {
	if canOpen(filepath.Join(t.TempDir(), "missing")) || !canOpen(os.Args[0]) {
		t.Fatal("wrong answer")
	}
	New().HasTTY() // either answer is right: it depends on how the tests are run
}
