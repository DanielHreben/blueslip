package wrap

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/store"
)

// sshHarness: the fake real ssh answers -G from h.dir/../gconf, -O check per
// the file "check" (ok|break|hang|fail), and otherwise runs the script in "conn".
// "hang" leaves a child sleeping, its pid in the file "hangpid".
// "break" and the file "breakG" make it unable to start again after that call.
type sshHarness struct {
	*harness

	root string
}

func newSSH(t *testing.T, mode config.Mode, conn string) *sshHarness {
	t.Helper()
	body := `root=$(dirname "$0")
case " $* " in
  *" -G "*) cat "$root/gconf"; [ -f "$root/holdG" ] && (sleep 5 &)
    [ -f "$root/breakG" ] && chmod -x "$0"; exit 0 ;;
  *" -O check "*) case $(cat "$root/check" 2>/dev/null) in
    ok) exit 0;; break) chmod -x "$0"; exit 0;; hang) sleep 30 & echo $! > "$root/hangpid"; wait;;
    *) echo "Control socket connect: Connection refused" >&2; exit 255;; esac ;;
esac
lc=""
prev=""
for a in "$@"; do case "$prev:$a" in -o:LocalCommand=*) lc="${a#LocalCommand=}";; esac; prev="$a"; done
. "$root/conn"`
	h := newHarness(t, mode, body)
	s := &sshHarness{harness: h, root: filepath.Dir(h.called)}
	s.gconf(h.sock, "none")
	s.conn(conn)
	h.env.Self = filepath.Join(s.root, "blueslip-mark")
	// a stand-in for "blueslip mark <id>": creates the mark file
	writeFile(t, h.env.Self, []byte("#!/bin/sh\ntouch \""+h.env.Paths.Marks+"/$2\"\n"), permExecutable)
	fp, ok := h.env.Proc.(fakeProc)
	if !ok {
		t.Fatalf("harness proc is %T, not a fakeProc", h.env.Proc)
	}
	h.env.Proc = fakeProc{anc: fp.anc}
	return s
}

func (s *sshHarness) gconf(agent, controlpath string) {
	s.gconfKey(agent, controlpath, s.pubFile)
}

func (s *sshHarness) gconfKey(agent, controlpath, identity string) {
	c := "hostname github.com\nuser git\nidentityagent " + agent + "\nidentityfile " + identity +
		"\ncontrolmaster auto\ncontrolpath " + controlpath + "\n"
	writeFile(s.t, filepath.Join(s.root, "gconf"), []byte(c), permFile)
}

func (s *sshHarness) conn(script string) {
	writeFile(s.t, filepath.Join(s.root, "conn"), []byte(script+"\n"), permFile)
}

func (s *sshHarness) check(v string) {
	writeFile(s.t, filepath.Join(s.root, "check"), []byte(v), permFile)
}

func (s *sshHarness) calls() []string {
	return strings.Split(strings.TrimSpace(string(readFile(s.t, s.called))), "\n")
}

const authThenSleep = `sh -c "$lc"; sleep 1; exit 0`

func TestNonConnectionArgsPassThrough(t *testing.T) {
	for _, args := range [][]string{{"-V"}, {"-G", "server"}, {"-O", "check", "server"}, {"-Q", "cipher"}} {
		s := newSSH(t, config.Enforce, "exit 0")
		s.check("ok")
		if code := SSH(&s.env, args); code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
		if c := s.calls(); len(c) != 1 || c[0] != strings.Join(args, " ") {
			t.Errorf("%v: calls %q", args, c)
		}
		if len(s.entries(t)) != 0 {
			t.Errorf("%v: logged", args)
		}
	}
}

func TestRemoteCommandFlagsAreNotOptions(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	SSH(&s.env, []string{ghTarget, "ls", "-V"})
	if len(s.entries(t)) != 1 {
		t.Fatalf("a remote command's -V was taken as ssh's: %v", s.calls())
	}
}

func TestSSHNotGated(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf("/elsewhere.sock", "none")
	if code := SSH(&s.env, []string{ghTarget}); code != 0 || s.lastOutcome(t) != outNotGated {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func socketAt(t *testing.T) string {
	t.Helper()
	// t.TempDir paths are too long for a unix socket (about 100 bytes at most).
	dir, err := os.MkdirTemp("/tmp", "cm") //nolint:usetesting // see above
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	p := filepath.Join(dir, "cm")
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", p)
	if err != nil {
		t.Fatal(err)
	}
	ul, ok := l.(*net.UnixListener)
	if !ok {
		t.Fatalf("listener is %T, not a unix listener", l)
	}
	ul.SetUnlinkOnClose(false)
	if err := ul.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSSHReused(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	if code := SSH(&s.env, []string{ghTarget}); code != 0 || s.lastOutcome(t) != "reused" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHStaleControlSocketRemoved(t *testing.T) {
	s := newSSH(t, config.LogOnly, authThenSleep)
	cp := socketAt(t)
	s.gconf(s.sock, cp)
	s.check("hang")
	start := time.Now()
	SSH(&s.env, []string{ghTarget})
	if _, err := os.Stat(cp); !os.IsNotExist(err) {
		t.Error("stale socket still there")
	}
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("took %s", took)
	}
	if s.lastOutcome(t) != "would-refuse" {
		t.Errorf("outcome %s", s.lastOutcome(t))
	}
	waitGone(t, filepath.Join(s.root, "hangpid"))
}

// waitGone fails unless the process whose pid is in pidFile is gone soon:
// a hung ssh -O check is killed with all its children.
func waitGone(t *testing.T, pidFile string) {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(string(readFile(t, pidFile))))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Error(err)
	}
	t.Error("the hung check's child outlived it")
}

func TestOwnedBySelf(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	writeFile(t, p, nil, permFile)
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !ownedBySelf(fi) {
		t.Error("own file not owned")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat is %T", fi.Sys())
	}
	other := *st
	other.Uid++
	if ownedBySelf(sysInfo{FileInfo: fi, sys: &other}) {
		t.Error("another user's file owned")
	}
	if ownedBySelf(sysInfo{FileInfo: fi}) {
		t.Error("a file without an owner owned")
	}
}

// sysInfo is a FileInfo with another Sys.
type sysInfo struct {
	os.FileInfo

	sys any
}

func (s sysInfo) Sys() any { return s.sys }

func TestSSHNotGatedSkipsControlCheck(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	cp := socketAt(t)
	s.gconf("/elsewhere.sock", cp)
	s.check("fail")
	if code := SSH(&s.env, []string{ghTarget}); code != 0 || s.lastOutcome(t) != outNotGated {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
	for _, c := range s.calls() {
		if strings.Contains(c, "-O check") {
			t.Errorf("checked the shared connection: %q", c)
		}
	}
	if !fileExists(cp) {
		t.Error("control socket removed")
	}
}

func TestSSHEnforceNoReason(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	code := SSH(&s.env, []string{ghTarget})
	if code != 80 || s.lastOutcome(t) != outNoReason {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
	for _, c := range s.calls() {
		if !strings.Contains(c, "-G") {
			t.Errorf("connected: %q", c)
		}
	}
}

func TestSSHApprovedViaMark(t *testing.T) {
	// macOS scans a new script on its first run (~0.4 s), so the limit has room;
	// the work after login (sleep 3) outlasts it.
	s := newSSH(t, config.Enforce, `sh -c "$lc"; sleep 3; exit 0`)
	s.env.Cfg.ApprovalLimit = 1500 * time.Millisecond
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 0 || s.lastOutcome(t) != outApproved {
		t.Fatalf("exit %d outcome %s: %s", code, s.lastOutcome(t), s.err)
	}
	e := s.entries(t)
	if w := e[len(e)-1].WaitMS; w >= 1500 {
		t.Errorf("wait %d ms", w)
	}
	if marks := readDir(t, s.env.Paths.Marks); len(marks) != 0 {
		t.Error("mark left behind")
	}
}

func TestSSHApprovedRemoteFailureKeepsExit(t *testing.T) {
	s := newSSH(t, config.Enforce, `sh -c "$lc"; exit 7`)
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget, "false"}); code != 7 || s.lastOutcome(t) != outApproved {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHTimesOutBeforeMark(t *testing.T) {
	s := newSSH(t, config.Enforce, "sleep 30")
	s.env.Cfg.ApprovalLimit = 300 * time.Millisecond
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 82 {
		t.Fatalf("exit %d", code)
	}
}

func TestSSHRefused(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "sign_and_send_pubkey: signing failed for ED25519 \"work-key\"" \
  "from agent: agent refused operation" >&2
echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 81 || s.lastOutcome(t) != outRefused {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHUnreachableIsFailed(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "ssh: connect to host github.com port 22: Connection refused" >&2; exit 255`)
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 255 || s.lastOutcome(t) != "failed" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHMatchesAliasOrHostname(t *testing.T) {
	for _, target := range []string{"github.com", "gh"} {
		s := newSSH(t, config.Enforce, authThenSleep)
		now := time.Now()
		r := store.Reason{ID: "t", Created: now, Expires: now.Add(time.Minute), Text: "x", Folder: s.dir, Target: target}
		if err := s.st.PutReason(r); err != nil {
			t.Fatal(err)
		}
		if code := SSH(&s.env, []string{"gh"}); code != 0 {
			t.Errorf("target %s: exit %d %s", target, code, s.err)
		}
	}
}

func TestSSHStdoutUntouched(t *testing.T) {
	data := randomBytes(t, 64*1024)
	s := newSSH(t, config.Enforce, `sh -c "$lc"; cat "$BLOB"`)
	blob := filepath.Join(t.TempDir(), "blob")
	writeFile(t, blob, data, permFile)
	s.env.Env = append(os.Environ(), "BLOB="+blob)
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 0 {
		t.Fatalf("exit %d: %s", code, s.err)
	}
	if !bytes.Equal(s.out.Bytes(), data) {
		t.Fatal("stdout differs")
	}
}

func TestSSHFastExitWaitFromMark(t *testing.T) {
	// LocalCommand runs, then ssh exits at once, before the poll sees the mark
	s := newSSH(t, config.Enforce, `sleep 0.4; sh -c "$lc"; exit 0`)
	s.reason(t)
	SSH(&s.env, []string{ghTarget})
	e := s.entries(t)
	if w := e[len(e)-1].WaitMS; w < 300 {
		t.Fatalf("wait %d ms, want the time until the mark", w)
	}
}

func TestSSHResolveDoesNotWaitForHeldStdout(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	writeFile(t, filepath.Join(s.root, "holdG"), nil, permFile)
	start := time.Now()
	SSH(&s.env, []string{ghTarget})
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("took %s: ssh -G's leftover child held the wrapper", took)
	}
}

func TestScanArgsOptionsAfterHost(t *testing.T) {
	cases := []struct {
		args    []string
		dest    string
		special bool
	}{
		{[]string{hostName, "-O", "check"}, hostName, true},
		{[]string{hostName, "-V"}, hostName, true},
		{[]string{hostName, "-p", "2222", "ls"}, hostName, false},
		{[]string{hostName, "ls", "-V"}, hostName, false},             // the remote command's -V
		{[]string{"-p", "22", hostName, "--", "-V"}, hostName, false}, // after --: the command
		{[]string{"-o", "SendEnv=GIT_PROTOCOL", ghTarget, "git-upload-pack 'x.git'"}, ghTarget, false},
		{[]string{"--", hostName}, hostName, false},
		{[]string{"-v", "--"}, "", false},
		{[]string{"-B", "eth0", hostName}, hostName, false}, // B is the first value flag
	}
	for _, c := range cases {
		dest, special := scanArgs(c.args)
		if dest != c.dest || special != c.special {
			t.Errorf("%q: got %q,%v want %q,%v", c.args, dest, special, c.dest, c.special)
		}
	}
}

func TestSSHBypassSkipsEverything(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	ownerTerminal(s.harness)
	if code := SSH(&s.env, []string{ghTarget}); code != 0 {
		t.Fatalf("exit %d: %s", code, s.err)
	}
	if c := s.calls(); len(c) != 1 || strings.Contains(c[0], "-G") || strings.Contains(c[0], "LocalCommand") {
		t.Fatalf("bypass still did setup work: %q", c)
	}
	if s.lastOutcome(t) != "bypassed" {
		t.Fatalf("outcome %s", s.lastOutcome(t))
	}
}

func TestSSHServerRejectsKeyIsFailed(t *testing.T) {
	s := newSSH(t, config.Enforce, `sh -c "$lc" >/dev/null 2>&1 || true
echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.conn(`echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget}); code != 255 || s.lastOutcome(t) != "failed" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

// Claude Code runs commands through "zsh -c source <snapshot> && …": the
// notice and the log must show the command itself, not that wrapper.
func claudeShell() procinfo.Proc {
	return procinfo.Proc{PID: 10, Name: "zsh", Args: []string{
		"/bin/zsh", "-c", "source /Users/me/.claude/shell-snapshots/snapshot-zsh-1.sh && eval 'ssh …'",
	}}
}

func TestSSHNoticeShowsRealCommand(t *testing.T) {
	s := newSSH(t, config.Enforce, authThenSleep)
	s.env.Proc = fakeProc{anc: []procinfo.Proc{claudeShell(), {PID: 9, Name: claudeName}}}
	s.reason(t)
	SSH(&s.env, []string{ghTarget, "git-upload-pack 'x.git'"})
	if len(s.notes.posts) != 1 {
		t.Fatalf("posts %v", s.notes.posts)
	}
	p := s.notes.posts[0]
	if !strings.Contains(p, "ssh git@github.com git-upload-pack 'x.git'") || strings.Contains(p, "snapshot") ||
		!strings.Contains(p, "push the spec") {
		t.Fatalf("notice %q", p)
	}
	if e := s.entries(t); e[len(e)-1].Command != "ssh git@github.com git-upload-pack 'x.git'" {
		t.Fatalf("logged command %q", e[len(e)-1].Command)
	}
}

// A session over a shared connection must not be able to fall back to a fresh
// login with the agent: ssh does that silently when the master refuses it.
func TestSSHReusedCannotFallBackToAgent(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	if code := SSH(&s.env, []string{ghTarget}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	run := s.calls()[len(s.calls())-1]
	for _, want := range []string{
		"IdentityAgent=none", "PubkeyAuthentication=no", "ControlMaster=no", "PasswordAuthentication=no",
		"KbdInteractiveAuthentication=no", "ProxyJump=none", "ProxyCommand=none",
	} {
		if !strings.Contains(run, want) {
			t.Errorf("run %q lacks %s", run, want)
		}
	}
}

// refusedMux: the master refuses the session (ssh then can't log in, as the
// agent is off); without the reuse options it's a fresh login.
const refusedMux = `case " $* " in
  *" IdentityAgent=none "*)
    echo "mux_client_request_session: session request failed: Session open refused by peer" >&2
    echo "git@github.com: Permission denied (publickey)." >&2; exit 255 ;;
esac
sh -c "$lc"; exit 0`

func TestSSHReusedRefusedNeedsReason(t *testing.T) {
	s := newSSH(t, config.Enforce, refusedMux)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	code := SSH(&s.env, []string{ghTarget})
	if code != 80 || s.lastOutcome(t) != outNoReason {
		t.Fatalf("exit %d outcome %s: %s", code, s.lastOutcome(t), s.err)
	}
	for _, c := range s.calls() {
		if strings.Contains(c, "LocalCommand") {
			t.Errorf("logged in fresh: %q", c)
		}
	}
	if len(s.notes.posts) != 0 {
		t.Errorf("notice posted: %v", s.notes.posts)
	}
}

func TestSSHReusedRefusedGoesThroughGate(t *testing.T) {
	s := newSSH(t, config.Enforce, refusedMux)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	s.reason(t)
	code := SSH(&s.env, []string{ghTarget})
	if code != 0 || s.lastOutcome(t) != outApproved {
		t.Fatalf("exit %d outcome %s: %s", code, s.lastOutcome(t), s.err)
	}
	last := s.calls()[len(s.calls())-1]
	if !strings.Contains(last, "ControlPath=none") || !strings.Contains(last, "LocalCommand") {
		t.Errorf("fresh login %q", last)
	}
	if len(s.notes.posts) != 1 {
		t.Errorf("notices %v", s.notes.posts)
	}
	if n := len(s.entries(t)); n != 1 {
		t.Errorf("%d log entries", n)
	}
}

// Only ssh's own failure (255) with the refusal message is a refused session:
// a remote command that fails and prints the same text is the session's.
func TestSSHReusedRemoteFailureIsNotARefusal(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "mux_client_request_session: session request failed" >&2; exit 1`)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	if code := SSH(&s.env, []string{ghTarget}); code != 1 || s.lastOutcome(t) != "reused" {
		t.Fatalf("exit %d outcome %s: %s", code, s.lastOutcome(t), s.err)
	}
	if strings.Contains(s.err.String(), "needs a new login") {
		t.Errorf("stderr %q", s.err)
	}
}

// A master that fails mid-session may have run the command already: no retry.
func TestSSHReusedMasterFailureIsNotRetried(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "mux_client_request_session: read from master failed: Broken pipe" >&2; exit 255`)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	s.reason(t)
	if code := SSH(&s.env, []string{ghTarget, "deploy"}); code != 255 {
		t.Fatalf("exit %d", code)
	}
	runs := 0
	for _, c := range s.calls() {
		if !strings.Contains(c, "-G") && !strings.Contains(c, "-O check") {
			runs++
		}
	}
	if runs != 1 {
		t.Errorf("ran %d times: %q", runs, s.calls())
	}
}

func TestExpandHome(t *testing.T) {
	home := fakeHome(t)
	if got := expandHome("~/x"); got != filepath.Join(home, "x") {
		t.Errorf("expanded %q", got)
	}
	if got := expandHome("/abs/~/x"); got != "/abs/~/x" {
		t.Errorf("absolute %q", got)
	}
}

func TestSSHResolveSkipsBareLines(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	gconf := filepath.Join(s.root, "gconf")
	writeFile(t, gconf, append([]byte("bare\n"), readFile(t, gconf)...), permFile)
	SSH(&s.env, []string{ghTarget})
	if e := s.entries(t); len(e) != 1 || e[0].Target != "github.com" {
		t.Fatalf("entries %+v", e)
	}
}

func TestSSHAgentFromEnvironment(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf("SSH_AUTH_SOCK", "/no/such/control")
	if code := SSH(&s.env, []string{ghTarget}); code != 80 || s.lastOutcome(t) != outNoReason {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHPrivateIdentityFile(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	s.gconfKey(s.sock, "none", strings.TrimSuffix(s.pubFile, ".pub"))
	SSH(&s.env, []string{ghTarget})
	if e := s.entries(t); len(e) != 1 || e[0].Key != keyName || e[0].Fingerprint == "" {
		t.Fatalf("entries %+v", e)
	}
}

func TestSSHSetupFaults(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	setVar(&s.env, depthVar, "1")
	if code := SSH(&s.env, []string{ghTarget}); code != 83 || s.wasCalled() {
		t.Errorf("nested: exit %d called %v", code, s.wasCalled())
	}
	s = newSSH(t, config.Enforce, "exit 0")
	s.env.Cfg.RealSSH = "/no/such/ssh"
	if code := SSH(&s.env, []string{ghTarget}); code != 83 || s.wasCalled() {
		t.Errorf("no real ssh: exit %d called %v", code, s.wasCalled())
	}
}

func TestSSHCantStart(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	writeFile(t, filepath.Join(s.root, "breakG"), nil, permFile)
	if code := SSH(&s.env, []string{ghTarget}); code != 83 || !strings.Contains(s.err.String(), "can't run") {
		t.Fatalf("exit %d: %s", code, s.err)
	}
}

func TestSSHReusedCantStart(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf(s.sock, socketAt(t))
	s.check("break")
	if code := SSH(&s.env, []string{ghTarget}); code != 83 || !strings.Contains(s.err.String(), "can't run") {
		t.Fatalf("exit %d: %s", code, s.err)
	}
}

func TestMark(t *testing.T) {
	paths := config.Paths{Marks: t.TempDir()}
	for _, id := range []string{"", "a/b", "..", "a.b"} {
		if Mark(&paths, id) == nil {
			t.Errorf("id %q taken", id)
		}
	}
	if err := Mark(&paths, "abc"); err != nil || !fileExists(filepath.Join(paths.Marks, "abc")) {
		t.Fatalf("mark: %v", err)
	}
	paths.Marks = filepath.Join(paths.Marks, "missing")
	if err := Mark(&paths, "abc"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("without the marks folder: %v", err)
	}
}
