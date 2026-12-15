package wrap

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/gate"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/runner"
	"github.com/DanielHreben/blueslip/internal/store"
)

const progName = "prog"

var errBroken = errors.New("broken")

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errBroken }

type brokenProc struct{}

func (brokenProc) Ancestors(int) ([]procinfo.Proc, error) { return nil, errBroken }
func (brokenProc) HasTTY() bool                           { return false }

type brokenNotifier struct{ fakeNotifier }

func (*brokenNotifier) Post(notify.Notification) error { return errBroken }

// brokenStore fails every read and write of the log and slips.
type brokenStore struct{ store.Store }

func (brokenStore) MatchReason(string, string, string, time.Time) (*store.Reason, error) {
	return nil, errBroken
}
func (brokenStore) Append(store.Entry) error                 { return errBroken }
func (brokenStore) Entries(time.Time) ([]store.Entry, error) { return nil, errBroken }

func TestSayfIgnoresWriteErrors(*testing.T) {
	sayf(brokenWriter{}, "%s\n", "nobody reads this")
}

func TestIDFromBytes(t *testing.T) {
	if id := idFrom(bytes.NewReader([]byte{1, 2, 3, 4, 5, 6, 7, 0xff})); id != "01020304050607ff" {
		t.Fatalf("id %q", id)
	}
}

func TestIDWithoutRandomness(t *testing.T) {
	if id := idFrom(brokenReader{}); len(id) != 16 {
		t.Fatalf("id %q", id)
	}
}

func TestRealBinaryConfiguredMissing(t *testing.T) {
	env := Env{Self: filepath.Join(t.TempDir(), "blueslip")}
	if _, err := realBinary(&env, "/no/such/program", progName); err == nil {
		t.Fatal("a missing configured program was accepted")
	}
}

func TestRealBinarySkipsWhatIsNotAProgram(t *testing.T) {
	root := t.TempDir()
	dirs := make([]string, 5)
	for i := range dirs {
		dirs[i] = filepath.Join(root, string(rune('a'+i)))
		mkdirAll(t, dirs[i], permDir)
	}
	// a: no prog; b: prog is a folder; c: not executable; d: blueslip itself; e: the real one
	mkdirAll(t, filepath.Join(dirs[1], progName), permDir)
	writeFile(t, filepath.Join(dirs[2], progName), nil, permFile)
	self := filepath.Join(dirs[3], progName)
	writeFile(t, self, nil, permExecutable)
	env := Env{Self: self, Getenv: func(string) string { return strings.Join(dirs[:4], ":") }}
	if _, err := realBinary(&env, "", progName); err == nil {
		t.Fatal("found a real program where there is none")
	}
	writeFile(t, filepath.Join(dirs[4], progName), nil, permExecutable)
	env.Getenv = func(string) string { return strings.Join(dirs, ":") }
	if got, err := realBinary(&env, "", progName); err != nil || got != filepath.Join(dirs[4], progName) {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestKeyFromPubRejectsOtherFiles(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	if _, ok := keyFromPub(h.keyFile); ok {
		t.Fatal("a private key file was read as a public key")
	}
}

func TestKeyWithoutCommentIsNamedByFile(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	line := strings.Fields(string(readFile(t, h.pubFile)))
	p := filepath.Join(h.dir, "deploy.pub")
	writeFile(t, p, []byte(line[0]+" "+line[1]+"\n"), permFile)
	if key, ok := keyFromPub(p); !ok || key.name != "deploy" || key.fingerprint == "" {
		t.Fatalf("key %+v, %v", key, ok)
	}
}

func TestGitTopFindsTheRepo(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(root, "repo")
	// the least git needs to see a repo
	for _, d := range []string{"sub", ".git/objects", ".git/refs"} {
		mkdirAll(t, filepath.Join(repo, d), permDir)
	}
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), permFile)
	if got := gitTop(filepath.Join(repo, "sub")); got != repo {
		t.Fatalf("top %q, want %q", got, repo)
	}
}

func TestCanonOfMissingPath(t *testing.T) {
	if got := canon("/no/such/a/../b"); got != "/no/such/b" {
		t.Fatalf("canon %q", got)
	}
}

func TestSetCommandKeepsThreeHundredCharacters(t *testing.T) {
	r := &request{}
	r.setCommand(strings.Repeat("é", commandLogLimit+5))
	if got := []rune(r.command); len(got) != commandLogLimit+1 || got[commandLogLimit] != '…' {
		t.Fatalf("command %d runes", len(got))
	}
}

func TestSetCommandKeepsExactlyThreeHundred(t *testing.T) {
	r := &request{}
	c := strings.Repeat("é", commandLogLimit)
	r.setCommand(c)
	if r.command != c {
		t.Fatalf("command %d runes", len([]rune(r.command)))
	}
}

func TestGitCommand(t *testing.T) {
	if got := gitCommand([]procinfo.Proc{{Name: gitName}}); got != gitName {
		t.Errorf("git without args: %q", got)
	}
	if got := gitCommand([]procinfo.Proc{{Name: claudeName}}); got != "" {
		t.Errorf("no git: %q", got)
	}
	anc := []procinfo.Proc{
		{Name: "bash", Args: []string{"/bin/bash", "-c", "x"}},
		{Name: "node", Args: []string{"/opt/bin/git", "push"}},
	}
	if got := gitCommand(anc); got != "/opt/bin/git push" {
		t.Errorf("git by its program path: %q", got)
	}
}

func TestBypassFactNeedsTheVariable(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	if newRequest(&h.env, "sign").facts.Bypass {
		t.Error("bypass without the variable")
	}
	setVar(&h.env, bypassVar, "1")
	if !newRequest(&h.env, "sign").facts.Bypass {
		t.Error("no bypass with the variable")
	}
}

func TestIsRefusal(t *testing.T) {
	for _, o := range []gate.Outcome{gate.RefusedOrLocked, gate.TimedOut, gate.Escalated} {
		if !isRefusal(string(o)) {
			t.Errorf("%s is not a refusal", o)
		}
	}
	for _, o := range []gate.Outcome{gate.Approved, gate.NoReason, gate.Failed, gate.Reused, ""} {
		if isRefusal(string(o)) {
			t.Errorf("%q is a refusal", o)
		}
	}
}

func TestRecentRefusalsCountsThisFolderOnly(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	now := time.Now()
	for _, e := range []store.Entry{
		{Time: now, Folder: h.dir, Outcome: string(gate.RefusedOrLocked)},
		{Time: now, Folder: h.dir, Outcome: outApproved},
		{Time: now, Folder: "/elsewhere", Outcome: string(gate.RefusedOrLocked)},
	} {
		if err := h.st.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	r := newRequest(&h.env, "sign")
	r.folder = h.dir
	if n := r.recentRefusals(); n != 1 {
		t.Fatalf("refusals %d", n)
	}
}

func TestRunOutcomeOfAFailedRun(t *testing.T) {
	failed := runner.Result{Exit: 1}
	cases := []struct {
		decided, want gate.Outcome
	}{
		{"", gate.Failed},
		{gate.WouldRefuse, gate.Failed},
		{gate.Reused, gate.Reused},
		{gate.NotGated, gate.NotGated},
	}
	for _, c := range cases {
		if got := runOutcome(gate.Decision{Outcome: c.decided}, failed, false); got != c.want {
			t.Errorf("decided %q: got %s, want %s", c.decided, got, c.want)
		}
	}
}

func TestBrokenProcIsAFault(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Proc = brokenProc{}
	if r := newRequest(&h.env, "sign"); len(r.faults) != 1 || !strings.Contains(r.faults[0], "broken") {
		t.Fatalf("faults %q", r.faults)
	}
}

func TestBrokenStore(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Store = brokenStore{}
	r := newRequest(&h.env, "sign")
	r.matchReason(hostName)
	if len(r.faults) != 1 {
		t.Errorf("faults %q", r.faults)
	}
	if n := r.recentRefusals(); n != 0 {
		t.Errorf("refusals %d", n)
	}
	r.finish(gate.Approved, runner.Result{})
	if !strings.Contains(h.err.String(), "couldn't write the log") {
		t.Errorf("stderr %q", h.err)
	}
	r.env.Store = nil
	if n := r.recentRefusals(); n != 0 {
		t.Errorf("no store: refusals %d", n)
	}
}

func TestNoticeThatFailsIsAWarning(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Notifier = &brokenNotifier{}
	newRequest(&h.env, "sign").notice()
	if !strings.Contains(h.err.String(), "couldn't post the notice") {
		t.Fatalf("stderr %q", h.err)
	}
}

// setVar makes env see k=v.
func setVar(env *Env, k, v string) {
	get := env.Getenv
	env.Getenv = func(name string) string {
		if name == k {
			return v
		}
		return get(name)
	}
}

// notAProgram points the real ssh and ssh-keygen at a file that can't be started.
func notAProgram(h *harness) {
	p := filepath.Join(h.dir, "not-a-program")
	writeFile(h.t, p, []byte("x"), permFile)
	h.env.Cfg.RealSSH, h.env.Cfg.RealSSHKeygen = p, p
}

// ownerTerminal makes the request come from the owner's terminal with bypass on.
func ownerTerminal(h *harness) {
	h.env.Proc = fakeProc{anc: []procinfo.Proc{{PID: 3, Name: "zsh"}, {PID: 2, Name: "Terminal"}}, tty: true}
	setVar(&h.env, bypassVar, "1")
}
