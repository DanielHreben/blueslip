package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/setup"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// backendOK is a key agent that answers with one key, or fails with err. Its socket is
// sock, or /fake.sock.
type backendOK struct {
	err  error
	sock string
}

// fakeName names the test's fake back-end and notifier.
const fakeName = "fake"

func (backendOK) Name() string { return fakeName }

func (b backendOK) Socket() string {
	if b.sock == "" {
		return "/fake.sock"
	}
	return b.sock
}
func (backendOK) Owns(string) bool { return false }
func (backendOK) KeyName(context.Context, []string) (backend.Key, bool) {
	return backend.Key{}, false
}

func (b backendOK) Health(context.Context) ([]string, error) {
	if b.err != nil {
		return nil, b.err
	}
	return []string{keyName}, nil
}

const noticesCheck = "notices"

// fakeNotifier needs whatever setup changes it's given, and its one check
// fails with err.
type fakeNotifier struct {
	err      error
	setupErr error
	changes  []setup.Change
}

func (*fakeNotifier) Name() string                     { return fakeName }
func (*fakeNotifier) Post(notify.Notification) error   { return nil }
func (n *fakeNotifier) Setup() ([]setup.Change, error) { return n.changes, n.setupErr }
func (*fakeNotifier) Remove() []setup.Change           { return nil }
func (n *fakeNotifier) Checks() []setup.Check {
	if n.err != nil {
		return []setup.Check{{Name: noticesCheck, Detail: n.err.Error(), Fix: "fix it"}}
	}
	return []setup.Check{{Name: noticesCheck, OK: true, Detail: "fine"}}
}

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
	w.home = realTempDir(t)
	w.self = filepath.Join(w.home, "go", "bin", "blueslip")
	w.realDir = filepath.Join(w.home, "real")
	for _, p := range []string{w.self, filepath.Join(w.realDir, "ssh"), filepath.Join(w.realDir, "ssh-keygen")} {
		mustMkdirAll(t, filepath.Dir(p), 0o755)
		mustWriteExecutable(t, p, "#!/bin/sh\n")
	}
	mustMkdirAll(t, filepath.Join(w.home, ".ssh"), 0o700)
	vars := map[string]string{
		"HOME":       w.home,
		envPath:      filepath.Join(w.home, ".local", "bin") + ":" + w.realDir,
		envGitConfig: filepath.Join(w.home, ".gitconfig"),
	}
	w.env.Getenv = func(k string) string { return vars[k] }
	w.env.Self = w.self
	w.env.Backends = []backend.Backend{backendOK{}}
	w.env.Cfg.KeyAgents = []config.KeyAgent{{Backend: fakeName}} // a listed agent; no-list doctor has its own tests
	w.env.Notifier = &fakeNotifier{}
	w.env.Paths.DataDir = filepath.Join(w.home, "data")
	w.env.Paths.Install = filepath.Join(w.home, "data", "install.json")
	w.env.Paths.Config = filepath.Join(w.home, ".config", "blueslip", "config.toml")
	t.Setenv("HOME", w.home) // anything that still reads the real HOME finds the fake one
	return w
}

func (w *setupWorld) gitGet(t *testing.T, key string) string {
	t.Helper()
	env := append(os.Environ(), "HOME="+w.home, "GIT_CONFIG_GLOBAL="+filepath.Join(w.home, ".gitconfig"))
	return strings.TrimSpace(gitOutput(t, env, "config", "--global", "--get", key))
}

func TestInstallAsksAndApplies(t *testing.T) {
	w := newSetup(t)
	var out bytes.Buffer
	code := Install(&w.env, nil, strings.NewReader("y\n"), &out)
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
	if code := Install(&w.env, nil, strings.NewReader("n\n"), &out); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Lstat(filepath.Join(w.home, ".local", "bin", "ssh")); !os.IsNotExist(err) {
		t.Error("link made")
	}
	if w.gitGet(t, "core.sshCommand") != "" {
		t.Error("git changed")
	}
}

func TestInstallRefusesForeignFile(t *testing.T) {
	w := newSetup(t)
	bin := filepath.Join(w.home, ".local", "bin")
	mustMkdirAll(t, bin, 0o755)
	mustWriteExecutable(t, filepath.Join(bin, "ssh"), "mine")
	var out bytes.Buffer
	if code := Install(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if mustRead(t, filepath.Join(bin, "ssh")) != "mine" {
		t.Error("overwritten")
	}
	if !strings.Contains(out.String(), filepath.Join(bin, "ssh")) {
		t.Errorf("doesn't name the file:\n%s", out.String())
	}
}

func TestDoctorAllOK(t *testing.T) {
	w := newSetup(t)
	Install(&w.env, []string{flagYes}, strings.NewReader(""), &bytes.Buffer{})
	var out bytes.Buffer
	if code := Doctor(&w.env, &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if strings.Contains(out.String(), "FAIL") {
		t.Errorf("%s", out.String())
	}
}

func TestDoctorReportsEachFault(t *testing.T) {
	home := func(w *setupWorld, parts ...string) string {
		return filepath.Join(append([]string{w.home}, parts...)...)
	}
	cases := map[string]func(w *setupWorld) error{
		"config":    func(w *setupWorld) error { w.env.CfgErr = errors.New("mode \"x\" is bad"); return nil },
		"PATH":      func(w *setupWorld) error { return os.Remove(home(w, ".local", "bin", "ssh")) },
		"scp, sftp": func(w *setupWorld) error { return os.Remove(home(w, ".local", "bin", "sftp")) },
		"git": func(w *setupWorld) error {
			return gitCommand(nil, "config", "--file", home(w, ".gitconfig"), "--unset", "core.sshCommand").Run()
		},
		"real binaries": func(w *setupWorld) error { return os.Remove(filepath.Join(w.realDir, "ssh-keygen")) },
		"key agent": func(w *setupWorld) error {
			w.env.Backends = []backend.Backend{backendOK{err: errors.New("no answer")}}
			return nil
		},
		"store, log": func(w *setupWorld) error { w.env.Store = nil; return nil },
		noticesCheck: func(w *setupWorld) error {
			w.env.Notifier = &fakeNotifier{err: errors.New("osascript failed")}
			return nil
		},
	}
	for name, breakIt := range cases {
		w := newSetup(t)
		Install(&w.env, []string{flagYes}, strings.NewReader(""), &bytes.Buffer{})
		if err := breakIt(w); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if code := Doctor(&w.env, &out); code != 1 {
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

func TestInstallAppliesNotifierSetup(t *testing.T) {
	w := newSetup(t)
	applied := false
	w.env.Notifier = &fakeNotifier{changes: []setup.Change{{
		Describe: "build the notifier",
		Apply:    func() (setup.Record, error) { applied = true; return setup.Record{}, nil },
	}}}
	var out bytes.Buffer
	if code := Install(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if !applied || !strings.Contains(out.String(), "  build the notifier") {
		t.Errorf("applied %v:\n%s", applied, out.String())
	}
}

func TestInstallStopsWhenNotifierSetupFails(t *testing.T) {
	w := newSetup(t)
	w.env.Notifier = &fakeNotifier{changes: []setup.Change{{
		Describe: "build the notifier",
		Apply:    func() (setup.Record, error) { return setup.Record{}, errors.New("codesign refused") },
	}}}
	var out bytes.Buffer
	if code := Install(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 1 ||
		!strings.Contains(out.String(), "codesign refused") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
}

func TestInstallWithoutNotifierSaysHow(t *testing.T) {
	w := newSetup(t)
	w.env.Notifier = &fakeNotifier{setupErr: errors.New("no blueslip-notify; go install it")}
	var out bytes.Buffer
	code := Install(&w.env, []string{flagYes}, strings.NewReader(""), &out)
	if code != 1 || !strings.Contains(out.String(), "notifier fake: no blueslip-notify") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if _, err := os.Lstat(filepath.Join(w.home, ".local", "bin", "ssh")); !os.IsNotExist(err) {
		t.Error("changed something before refusing")
	}
}

func TestDoctorGitNeedsTheRightLinks(t *testing.T) {
	// Any link reaches blueslip, but only blueslip-sign signs and only ssh connects.
	for key, link := range map[string]string{"gpg.ssh.program": "blueslip", "core.sshCommand": "blueslip-sign"} {
		w := newSetup(t)
		Install(&w.env, []string{flagYes}, strings.NewReader(""), &bytes.Buffer{})
		gitconfig := filepath.Join(w.home, ".gitconfig")
		mustGit(t, "config", "--file", gitconfig, key, filepath.Join(w.home, ".local", "bin", link))
		var out bytes.Buffer
		if code := Doctor(&w.env, &out); code != 1 || !strings.Contains(out.String(), "FAIL git") {
			t.Errorf("%s → %s: exit %d:\n%s", key, link, code, out.String())
		}
	}
}

func TestHomeOfFallsBackToTheProcess(t *testing.T) {
	te := newEnv(t)
	dir := realTempDir(t)
	t.Setenv("HOME", dir)
	if got := homeOf(&te.env); got != dir {
		t.Errorf("got %q", got)
	}
	t.Setenv("HOME", "")
	if got := homeOf(&te.env); got != "" {
		t.Errorf("without HOME: got %q", got)
	}
}

func TestRealOnConfigured(t *testing.T) {
	w := newSetup(t)
	realSSH := filepath.Join(w.realDir, "ssh")
	for _, c := range []struct{ configured, want, wantErr string }{
		{realSSH, realSSH, ""},
		{filepath.Join(w.realDir, "missing"), "", "no such file"},
		{w.self, "", "is blueslip itself"},
	} {
		got, err := realOn(&w.env, c.configured, "ssh")
		wrongErr := c.wantErr == "" && err != nil || c.wantErr != "" && !strings.Contains(fmt.Sprint(err), c.wantErr)
		if got != c.want || wrongErr {
			t.Errorf("%s: got %q, %v", c.configured, got, err)
		}
	}
}

func TestFirstErr(t *testing.T) {
	if err := firstErr(nil, nil); err != nil {
		t.Errorf("got %v", err)
	}
	if err := firstErr(nil, errBroken); !errors.Is(err, errBroken) {
		t.Errorf("got %v", err)
	}
}

// withJumpHost gives the fake HOME an ssh config, and the fake real ssh a
// `-G` that shows a ProxyJump for the host jumpy only. For broken it shows
// one too, but then fails, so it can't be trusted.
func (w *setupWorld) withJumpHost(t *testing.T) {
	t.Helper()
	sshConfig := "Host jumpy plain *.wild !neg\n  ProxyJump bastion\n\nhost broken\nHost\n"
	if err := os.WriteFile(filepath.Join(w.home, ".ssh", "config"), []byte(sshConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	mustWriteExecutable(t, filepath.Join(w.realDir, "ssh"), `#!/bin/sh
case "$2" in
jumpy) printf 'host jumpy\nproxyjump bastion\n' ;;
broken) printf 'host broken\nproxyjump bastion\n'; exit 1 ;;
*) printf 'host %s\nproxyjump none\n' "$2" ;;
esac
`)
}

func TestSSHConfigHostsListsConcreteNames(t *testing.T) {
	w := newSetup(t)
	w.withJumpHost(t)
	if got := sshConfigHosts(&w.env); !slices.Equal(got, []string{"jumpy", "plain", "broken"}) {
		t.Errorf("got %q", got)
	}
}

func TestDoctorWarnsAboutJumpHosts(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	w.withJumpHost(t)
	var out bytes.Buffer
	if code := Doctor(&w.env, &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "warn jump hosts     ProxyJump on jumpy →") {
		t.Errorf("no warning:\n%s", out.String())
	}
}

func TestJumpHostsNeedARealSSH(t *testing.T) {
	w := newSetup(t)
	w.withJumpHost(t)
	if got := jumpHosts(&w.env, ""); got != nil {
		t.Errorf("got %q", got)
	}
}

func TestCheckPathNamesTheFirstSSH(t *testing.T) {
	w := newSetup(t)
	if c := checkPath(&w.env); c.OK || c.Detail != "the first ssh on PATH is "+filepath.Join(w.realDir, "ssh") {
		t.Errorf("got %+v", c)
	}
	w.setenv(envPath, "")
	if c := checkPath(&w.env); c.OK || c.Detail != "the first ssh on PATH is nothing" {
		t.Errorf("without PATH: got %+v", c)
	}
}

// Only the env's GIT_CONFIG_GLOBAL counts: without one, git reads HOME's, never this process's.
func TestGitGlobalIgnoresTheProcessGitConfig(t *testing.T) {
	w := newSetup(t)
	mustGit(t, "config", "--file", filepath.Join(w.home, ".gitconfig"), keySSHCommand, sshVerbose)
	stray := filepath.Join(realTempDir(t), "stray")
	mustGit(t, "config", "--file", stray, keySSHCommand, "ssh -4")
	t.Setenv(envGitConfig, stray)
	w.setenv(envGitConfig, "")
	if got := gitSetting(&w.env, keySSHCommand); got != sshVerbose {
		t.Errorf("got %q", got)
	}
}

// keyAgentChecks are doctor's key-agent checks with no list in the config, for agents
// at socks: an existing file stands for a socket that's there.
func keyAgentChecks(t *testing.T, agents ...backendOK) []setup.Check {
	t.Helper()
	w := newSetup(t)
	w.env.Cfg.KeyAgents = nil
	w.env.Backends = nil
	for _, a := range agents {
		w.env.Backends = append(w.env.Backends, a)
	}
	return checkBackends(&w.env)
}

func TestDoctorDefaultAgentNotFound(t *testing.T) {
	there := filepath.Join(realTempDir(t), "there.sock")
	mustWriteExecutable(t, there, "")
	missing := filepath.Join(realTempDir(t), "missing.sock")
	cs := keyAgentChecks(t, backendOK{sock: missing}, backendOK{sock: there})
	if len(cs) != 2 || !cs[0].OK || !strings.Contains(cs[0].Detail, "not found at "+missing) ||
		!cs[1].OK || !strings.Contains(cs[1].Detail, "answers") {
		t.Fatalf("checks %+v", cs)
	}
}

func TestDoctorFailsWhenNoAgentAnswers(t *testing.T) {
	missing := filepath.Join(realTempDir(t), "missing.sock")
	cs := keyAgentChecks(t, backendOK{sock: missing})
	last := cs[len(cs)-1]
	if len(cs) != 2 || last.OK || last.WarnOnly || last.Detail != "no key agent answers" ||
		!strings.Contains(last.Fix, "[[key_agent]]") {
		t.Fatalf("checks %+v", cs)
	}
}

func TestDoctorDefaultAgentThereButSilentFails(t *testing.T) {
	there := filepath.Join(realTempDir(t), "there.sock")
	mustWriteExecutable(t, there, "")
	cs := keyAgentChecks(t, backendOK{sock: there, err: errors.New("no answer")})
	if len(cs) != 2 || cs[0].OK || cs[1].OK {
		t.Fatalf("checks %+v", cs)
	}
}

// signingChecks are doctor's signing-key checks with the given git settings, key=value.
func signingChecks(t *testing.T, w *setupWorld, settings ...string) []setup.Check {
	t.Helper()
	gc := filepath.Join(w.home, ".gitconfig")
	for _, kv := range settings {
		k, v, _ := strings.Cut(kv, "=")
		mustGit(t, "config", "--file", gc, k, v)
	}
	return checkSigningKey(&w.env)
}

func TestDoctorSigningKeyReadable(t *testing.T) {
	w := newSetup(t)
	pub := filepath.Join(w.home, ".ssh", "work.pub")
	const line = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl me@host\n"
	mustWriteExecutable(t, pub, line)
	cs := signingChecks(t, w, "gpg.format=ssh", "user.signingKey=~/.ssh/work")
	want := filepath.Join(w.home, ".ssh", "work")
	if len(cs) != 1 || !cs[0].OK || cs[0].Name != "signing key" || cs[0].Detail != want {
		t.Fatalf("checks %+v", cs)
	}
}

func TestDoctorSigningKeyUnreadableWarns(t *testing.T) {
	w := newSetup(t)
	cs := signingChecks(t, w, "gpg.format=ssh", "user.signingKey=/nonexistent/id_ecdsa.pub")
	if len(cs) != 1 || cs[0].OK || !cs[0].WarnOnly || cs[0].Detail != "can't read /nonexistent/id_ecdsa.pub" ||
		!strings.Contains(cs[0].Fix, "copy the public key into ~/.ssh") ||
		!strings.Contains(cs[0].Fix, "access other apps' data") {
		t.Fatalf("checks %+v", cs)
	}
}

func TestDoctorSigningKeyNotChecked(t *testing.T) {
	cases := map[string][]string{
		"openpgp":     {"gpg.format=openpgp", "user.signingKey=/nonexistent.pub"},
		"literal key": {"gpg.format=ssh", "user.signingKey=key::ssh-ed25519 AAAA"},
		"unset":       {"gpg.format=ssh"},
		"no format":   {"user.signingKey=/nonexistent.pub"},
	}
	for name, settings := range cases {
		if cs := signingChecks(t, newSetup(t), settings...); len(cs) != 0 {
			t.Errorf("%s: checks %+v", name, cs)
		}
	}
}

// An agent that quit may leave its socket behind: with no list, that's not found too.
func TestDoctorDefaultAgentLeftItsSocket(t *testing.T) {
	there := filepath.Join(realTempDir(t), "there.sock")
	mustWriteExecutable(t, there, "")
	refused := fmt.Errorf("key agent at %s doesn't answer: %w", there, syscall.ECONNREFUSED)
	running := filepath.Join(realTempDir(t), "running.sock")
	mustWriteExecutable(t, running, "")
	cs := keyAgentChecks(t, backendOK{sock: there, err: refused}, backendOK{sock: running})
	if len(cs) != 2 || !cs[0].OK || !strings.Contains(cs[0].Detail, "not running") || !cs[1].OK {
		t.Fatalf("checks %+v", cs)
	}
}
