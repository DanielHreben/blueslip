package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

type backendOK struct{ err error }

func (backendOK) Name() string                                    { return "fake" }
func (backendOK) Owns(string) bool                                { return false }
func (backendOK) KeyName(context.Context, string) (string, error) { return "", nil }
func (b backendOK) Health(context.Context) ([]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return []string{"work-key"}, nil
}

type notifierErr struct{ err error }

func (notifierErr) Post(notify.Notification) error { return nil }
func (n notifierErr) Test() error                  { return n.err }

type setupWorld struct {
	env                 wrap.Env
	home, self, realDir string
}

// newSetup: a fake HOME, a fake blueslip binary, and a dir with fake real ssh
// and ssh-keygen, with PATH = ~/.local/bin : realDir.
func newSetup(t *testing.T) *setupWorld {
	t.Helper()
	te := newEnv(t)
	w := &setupWorld{env: te.env}
	w.home, _ = filepath.EvalSymlinks(t.TempDir())
	w.self = filepath.Join(w.home, "go", "bin", "blueslip")
	w.realDir = filepath.Join(w.home, "real")
	for _, p := range []string{w.self, filepath.Join(w.realDir, "ssh"), filepath.Join(w.realDir, "ssh-keygen")} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	os.MkdirAll(filepath.Join(w.home, ".ssh"), 0o700)
	vars := map[string]string{
		"HOME":              w.home,
		"PATH":              filepath.Join(w.home, ".local", "bin") + ":" + w.realDir,
		"GIT_CONFIG_GLOBAL": filepath.Join(w.home, ".gitconfig"),
	}
	w.env.Getenv = func(k string) string { return vars[k] }
	w.env.Self = w.self
	w.env.Backend = backendOK{}
	w.env.Notifier = notifierErr{}
	bundleBuilder.AllowTemp = true
	bundleBuilder.Run = func(string, ...string) error { return nil }
	newAppNotifier = func(string, string) notify.Notifier { return notifierErr{} }
	return w
}

// withNotifier puts a fake blueslip-notify next to the fake blueslip.
func (w *setupWorld) withNotifier() *setupWorld {
	os.WriteFile(filepath.Join(filepath.Dir(w.self), "blueslip-notify"), []byte("n"), 0o755)
	return w
}

func (w *setupWorld) gitGet(t *testing.T, key string) string {
	cmd := exec.Command("git", "config", "--global", "--get", key)
	cmd.Env = append(os.Environ(), "HOME="+w.home, "GIT_CONFIG_GLOBAL="+filepath.Join(w.home, ".gitconfig"))
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

func TestInstallAsksAndApplies(t *testing.T) {
	w := newSetup(t).withNotifier()
	var out bytes.Buffer
	code := Install(w.env, nil, strings.NewReader("y\n"), &out)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "Apply these changes? [y/N]") {
		t.Errorf("didn't ask:\n%s", out.String())
	}
	bin := filepath.Join(w.home, ".local", "bin")
	for _, name := range []string{"ssh", "blueslip-sign", "blueslip", "scp", "sftp"} {
		if target, err := os.Readlink(filepath.Join(bin, name)); err != nil || target != w.self {
			t.Errorf("%s -> %q, %v", name, target, err)
		}
	}
	if got := w.gitGet(t, "gpg.ssh.program"); got != filepath.Join(bin, "blueslip-sign") {
		t.Errorf("gpg.ssh.program %q", got)
	}
	if got := w.gitGet(t, "core.sshCommand"); got != filepath.Join(bin, "ssh") {
		t.Errorf("core.sshCommand %q", got)
	}
}

func TestInstallDeclined(t *testing.T) {
	w := newSetup(t)
	var out bytes.Buffer
	if code := Install(w.env, nil, strings.NewReader("n\n"), &out); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Lstat(filepath.Join(w.home, ".local", "bin", "ssh")); !os.IsNotExist(err) {
		t.Errorf("link made")
	}
	if w.gitGet(t, "core.sshCommand") != "" {
		t.Errorf("git changed")
	}
}

func TestInstallRefusesForeignFile(t *testing.T) {
	w := newSetup(t)
	bin := filepath.Join(w.home, ".local", "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "ssh"), []byte("mine"), 0o755)
	var out bytes.Buffer
	if code := Install(w.env, []string{"--yes"}, strings.NewReader(""), &out); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(bin, "ssh")); string(b) != "mine" {
		t.Errorf("overwritten")
	}
	if !strings.Contains(out.String(), filepath.Join(bin, "ssh")) {
		t.Errorf("doesn't name the file:\n%s", out.String())
	}
}

func TestDoctorAllOK(t *testing.T) {
	w := newSetup(t).withNotifier()
	Install(w.env, []string{"--yes"}, strings.NewReader(""), &bytes.Buffer{})
	var out bytes.Buffer
	if code := Doctor(w.env, &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if strings.Contains(out.String(), "FAIL") {
		t.Errorf("%s", out.String())
	}
}

func TestDoctorReportsEachFault(t *testing.T) {
	cases := map[string]func(w *setupWorld){
		"config":    func(w *setupWorld) { w.env.CfgErr = errors.New("mode \"x\" is bad") },
		"PATH":      func(w *setupWorld) { os.Remove(filepath.Join(w.home, ".local", "bin", "ssh")) },
		"scp, sftp": func(w *setupWorld) { os.Remove(filepath.Join(w.home, ".local", "bin", "sftp")) },
		"git": func(w *setupWorld) {
			exec.Command("git", "config", "--file", filepath.Join(w.home, ".gitconfig"), "--unset", "core.sshCommand").Run()
		},
		"real binaries": func(w *setupWorld) { os.Remove(filepath.Join(w.realDir, "ssh-keygen")) },
		"back-end":      func(w *setupWorld) { w.env.Backend = backendOK{err: errors.New("no answer")} },
		"store, log":    func(w *setupWorld) { w.env.Store = nil },
		"notices":       func(w *setupWorld) { w.env.Notifier = notifierErr{err: errors.New("osascript failed")} },
	}
	for name, breakIt := range cases {
		w := newSetup(t).withNotifier()
		Install(w.env, []string{"--yes"}, strings.NewReader(""), &bytes.Buffer{})
		breakIt(w)
		var out bytes.Buffer
		if code := Doctor(w.env, &out); code != 1 {
			t.Errorf("%s: exit %d", name, code)
		}
		found := false
		for line := range strings.SplitSeq(out.String(), "\n") {
			if strings.HasPrefix(line, "FAIL "+name) && strings.Contains(line, "→") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no FAIL line with a fix:\n%s", name, out.String())
		}
	}
}

func TestInstallBuildsTheApp(t *testing.T) {
	w := newSetup(t)
	os.WriteFile(filepath.Join(filepath.Dir(w.self), "blueslip-notify"), []byte("notifier"), 0o755)
	var out bytes.Buffer
	if code := Install(w.env, []string{"--yes"}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	app := filepath.Join(w.home, "Applications", "BlueSlip.app")
	if b, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "blueslip-notify")); err != nil || string(b) != "notifier" {
		t.Fatalf("app binary: %q %v\n%s", b, err, out.String())
	}
	if !strings.Contains(out.String(), "build "+app) {
		t.Errorf("didn't list the app among the changes:\n%s", out.String())
	}
}

func TestInstallWithoutNotifierSaysHow(t *testing.T) {
	w := newSetup(t)
	var out bytes.Buffer
	if code := Install(w.env, []string{"--yes"}, strings.NewReader(""), &out); code != 1 || !strings.Contains(out.String(), "cmd/blueslip-notify") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestDoctorReportsMissingApp(t *testing.T) {
	w := newSetup(t)
	os.WriteFile(filepath.Join(filepath.Dir(w.self), "blueslip-notify"), []byte("n"), 0o755)
	Install(w.env, []string{"--yes"}, strings.NewReader(""), &bytes.Buffer{})
	os.RemoveAll(filepath.Join(w.home, "Applications", "BlueSlip.app"))
	var out bytes.Buffer
	if code := Doctor(w.env, &out); code != 1 || !strings.Contains(out.String(), "FAIL BlueSlip.app") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestDoctorGitNeedsTheRightLinks(t *testing.T) {
	// Any link reaches blueslip, but only blueslip-sign signs and only ssh connects.
	for key, link := range map[string]string{"gpg.ssh.program": "blueslip", "core.sshCommand": "blueslip-sign"} {
		w := newSetup(t).withNotifier()
		Install(w.env, []string{"--yes"}, strings.NewReader(""), &bytes.Buffer{})
		exec.Command("git", "config", "--file", filepath.Join(w.home, ".gitconfig"), key, filepath.Join(w.home, ".local", "bin", link)).Run()
		var out bytes.Buffer
		if code := Doctor(w.env, &out); code != 1 || !strings.Contains(out.String(), "FAIL git") {
			t.Errorf("%s → %s: exit %d:\n%s", key, link, code, out.String())
		}
	}
}
