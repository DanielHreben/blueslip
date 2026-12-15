package wrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/config"
)

// copyHarness: PATH has a bin folder with an "ssh" link to blueslip, then a
// folder with the real scp and sftp (fakes that record their args and
// BLUESLIP_DEPTH).
type copyHarness struct {
	*harness

	link, real string
}

func newCopy(t *testing.T) *copyHarness {
	t.Helper()
	h := newHarness(t, config.Enforce, "exit 0")
	root := filepath.Dir(h.called)
	writeFile(t, h.env.Self, []byte("#!/bin/sh\n"), permExecutable)
	bin, realDir := filepath.Join(root, "bin"), filepath.Join(root, "real")
	mkdirAll(t, bin, permDir)
	mkdirAll(t, realDir, permDir)
	c := &copyHarness{harness: h, link: filepath.Join(bin, "ssh"), real: realDir}
	if err := os.Symlink(h.env.Self, c.link); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"scp", "sftp"} {
		script := "#!/bin/sh\necho \"depth=$BLUESLIP_DEPTH $*\" >> " + h.called + "\nexit 3\n"
		writeFile(t, filepath.Join(realDir, n), []byte(script), permExecutable)
		// Blue Slip's own link: never the real one
		if err := os.Symlink(h.env.Self, filepath.Join(bin, n)); err != nil {
			t.Fatal(err)
		}
	}
	getenv := h.env.Getenv
	h.env.Getenv = func(k string) string {
		if k == "PATH" {
			return bin + ":" + realDir + ":/usr/bin:/bin"
		}
		return getenv(k)
	}
	return c
}

func (c *copyHarness) calls() string {
	return strings.TrimSpace(string(readFile(c.t, c.called)))
}

func TestCopyRunsRealProgramWithBlueslipSSH(t *testing.T) {
	for _, name := range []string{"scp", "sftp"} {
		c := newCopy(t)
		code := Copy(&c.env, name, []string{"-q", "files/me.pub", "server:.ssh/x"})
		if code != 3 {
			t.Fatalf("%s: exit %d: %s", name, code, c.err)
		}
		if got, want := c.calls(), "depth= -S "+c.link+" -q files/me.pub server:.ssh/x"; got != want {
			t.Errorf("%s: called %q, want %q", name, got, want)
		}
	}
}

func TestCopyRefusesOwnProgram(t *testing.T) {
	for _, args := range [][]string{
		{"-S", usrBinSSH, "a", remoteDst},
		{"-rS/usr/bin/ssh", "a", remoteDst},
		{"-qS", "x", "a", remoteDst},
		{"-s", "-S", usrBinSSH, "a", remoteDst},
		{"-B", "-S", usrBinSSH, "a", remoteDst},
		{"-R", "-S", usrBinSSH, "a", remoteDst},
	} { // scp's -s, -B, -R take no value
		c := newCopy(t)
		if code := Copy(&c.env, "scp", args); code != 83 {
			t.Errorf("%v: exit %d", args, code)
		}
		if c.calls() != "" {
			t.Errorf("%v: ran %q", args, c.calls())
		}
		if !strings.Contains(c.err.String(), "-S") {
			t.Errorf("%v: message %q", args, c.err)
		}
	}
}

func TestCopyIgnoresSInValuesAndOperands(t *testing.T) {
	c := newCopy(t)
	if code := Copy(&c.env, "scp", []string{"-i", "-S", "-o", "User=S", "a-S", "b:-S"}); code != 3 {
		t.Fatalf("exit %d: %s", code, c.err)
	}
}

func TestCopyWithoutSSHLinkIsSetupError(t *testing.T) {
	c := newCopy(t)
	remove(t, c.link)
	if code := Copy(&c.env, "scp", []string{"a", remoteDst}); code != 83 || c.calls() != "" {
		t.Fatalf("exit %d, ran %q", code, c.calls())
	}
}

func TestCopySFTPValueFlags(t *testing.T) {
	c := newCopy(t)
	// in sftp, -B, -R and -s take a value
	if code := Copy(&c.env, "sftp", []string{"-B", "-S", "-R", "-S", "-s", "-S", hostName}); code != 3 {
		t.Fatalf("exit %d: %s", code, c.err)
	}
	if code := Copy(&c.env, "sftp", []string{"-B", "1", "-S", usrBinSSH, hostName}); code != 83 {
		t.Fatalf("own -S after -B: exit %d", code)
	}
}

func TestCopySetupFaults(t *testing.T) {
	c := newCopy(t)
	setVar(&c.env, depthVar, "1")
	if code := Copy(&c.env, "scp", []string{"a", remoteDst}); code != 83 || c.calls() != "" {
		t.Errorf("nested: exit %d, ran %q", code, c.calls())
	}
	c = newCopy(t)
	remove(t, filepath.Join(c.real, "scp"))
	setVar(&c.env, "PATH", filepath.Dir(c.link)+":"+c.real) // no system scp either
	if code := Copy(&c.env, "scp", []string{"a", remoteDst}); code != 83 || !strings.Contains(c.err.String(), "no real") {
		t.Errorf("no real scp: exit %d: %s", code, c.err)
	}
	c = newCopy(t)
	remove(t, c.env.Self)
	if code := Copy(&c.env, "scp", []string{"a", remoteDst}); code != 83 || c.calls() != "" {
		t.Errorf("no blueslip: exit %d, ran %q", code, c.calls())
	}
}

func TestCopyCantStart(t *testing.T) {
	c := newCopy(t)
	writeFile(t, filepath.Join(c.real, "scp"), []byte("not a program\n"), permExecutable)
	code := Copy(&c.env, "scp", []string{"a", remoteDst})
	if code != 83 || !strings.Contains(c.err.String(), "can't run") {
		t.Fatalf("exit %d: %s", code, c.err)
	}
}

func TestOwnProgramOptionsOnly(t *testing.T) {
	if ownProgram("scp", []string{"-q"}) {
		t.Error("-q chose a program")
	}
	if f := copyValueFlags("rsync"); f != "" {
		t.Errorf("rsync flags %q", f)
	}
}

func TestCopyKeepsTheGivenEnvironment(t *testing.T) {
	c := newCopy(t)
	script := "#!/bin/sh\necho \"$BLUESLIP_TEST_MARK\" >> " + c.called + "\nexit 3\n"
	writeFile(t, filepath.Join(c.real, "scp"), []byte(script), permExecutable)
	c.env.Env = []string{"BLUESLIP_TEST_MARK=given"}
	if code := Copy(&c.env, "scp", []string{"a", remoteDst}); code != 3 || c.calls() != "given" {
		t.Fatalf("exit %d, called %q: %s", code, c.calls(), c.err)
	}
}
