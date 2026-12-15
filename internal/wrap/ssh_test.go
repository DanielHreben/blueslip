package wrap

import (
	"bytes"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/store"
)

// sshHarness: the fake real ssh answers -G from h.dir/../gconf, -O check per
// the file "check" (ok|hang|fail), and otherwise runs the script in "conn".
type sshHarness struct {
	*harness

	root string
}

func newSSH(t *testing.T, mode config.Mode, conn string) *sshHarness {
	t.Helper()
	body := `root=$(dirname "$0")
case " $* " in
  *" -G "*) cat "$root/gconf"; [ -f "$root/holdG" ] && (sleep 5 &); exit 0 ;;
  *" -O check "*) case $(cat "$root/check" 2>/dev/null) in ok) exit 0;; hang) sleep 30;; *) echo "Control socket connect: Connection refused" >&2; exit 255;; esac ;;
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
	os.WriteFile(h.env.Self, []byte("#!/bin/sh\ntouch \""+h.env.Paths.Marks+"/$2\"\n"), 0o755)
	h.env.Proc = fakeProc{anc: h.env.Proc.(fakeProc).anc}
	return s
}

func (s *sshHarness) gconf(agent, controlpath string) {
	c := "hostname github.com\nuser git\nidentityagent " + agent + "\nidentityfile " + s.pubFile + "\ncontrolmaster auto\ncontrolpath " + controlpath + "\n"
	os.WriteFile(filepath.Join(s.root, "gconf"), []byte(c), 0o644)
}

func (s *sshHarness) conn(script string) {
	os.WriteFile(filepath.Join(s.root, "conn"), []byte(script+"\n"), 0o644)
}

func (s *sshHarness) check(v string) { os.WriteFile(filepath.Join(s.root, "check"), []byte(v), 0o644) }

func (s *sshHarness) calls() []string {
	b, _ := os.ReadFile(s.called)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

const authThenSleep = `sh -c "$lc"; sleep 1; exit 0`

func TestNonConnectionArgsPassThrough(t *testing.T) {
	for _, args := range [][]string{{"-V"}, {"-G", "server"}, {"-O", "check", "server"}, {"-Q", "cipher"}} {
		s := newSSH(t, config.Enforce, "exit 0")
		s.check("ok")
		if code := SSH(s.env, args); code != 0 {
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
	SSH(s.env, []string{"git@github.com", "ls", "-V"})
	if len(s.entries(t)) != 1 {
		t.Fatalf("a remote command's -V was taken as ssh's: %v", s.calls())
	}
}

func TestSSHNotGated(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf("/elsewhere.sock", "none")
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 || s.lastOutcome(t) != "not-gated" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func socketAt(t *testing.T) string {
	dir, _ := os.MkdirTemp("/tmp", "cm")
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := filepath.Join(dir, "cm")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	return p
}

func TestSSHReused(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 || s.lastOutcome(t) != "reused" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHStaleControlSocketRemoved(t *testing.T) {
	s := newSSH(t, config.LogOnly, authThenSleep)
	cp := socketAt(t)
	s.gconf(s.sock, cp)
	s.check("hang")
	start := time.Now()
	SSH(s.env, []string{"git@github.com"})
	if _, err := os.Stat(cp); !os.IsNotExist(err) {
		t.Errorf("stale socket still there")
	}
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("took %s", took)
	}
	if s.lastOutcome(t) != "would-refuse" {
		t.Errorf("outcome %s", s.lastOutcome(t))
	}
}

func TestSSHEnforceNoReason(t *testing.T) {
	s := newSSH(t, config.Enforce, "exit 0")
	code := SSH(s.env, []string{"git@github.com"})
	if code != 80 || s.lastOutcome(t) != "no-reason" {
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
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 || s.lastOutcome(t) != "approved" {
		t.Fatalf("exit %d outcome %s: %s", code, s.lastOutcome(t), s.err)
	}
	e := s.entries(t)
	if w := e[len(e)-1].WaitMS; w >= 1500 {
		t.Errorf("wait %d ms", w)
	}
	if marks, _ := os.ReadDir(s.env.Paths.Marks); len(marks) != 0 {
		t.Errorf("mark left behind")
	}
}

func TestSSHApprovedRemoteFailureKeepsExit(t *testing.T) {
	s := newSSH(t, config.Enforce, `sh -c "$lc"; exit 7`)
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com", "false"}); code != 7 || s.lastOutcome(t) != "approved" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHTimesOutBeforeMark(t *testing.T) {
	s := newSSH(t, config.Enforce, "sleep 30")
	s.env.Cfg.ApprovalLimit = 300 * time.Millisecond
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com"}); code != 82 {
		t.Fatalf("exit %d", code)
	}
}

func TestSSHRefused(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "sign_and_send_pubkey: signing failed for ED25519 \"work-key\" from agent: agent refused operation" >&2; echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com"}); code != 81 || s.lastOutcome(t) != "refused-or-locked" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHUnreachableIsFailed(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "ssh: connect to host github.com port 22: Connection refused" >&2; exit 255`)
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com"}); code != 255 || s.lastOutcome(t) != "failed" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

func TestSSHMatchesAliasOrHostname(t *testing.T) {
	for _, target := range []string{"github.com", "gh"} {
		s := newSSH(t, config.Enforce, authThenSleep)
		now := time.Now()
		s.st.PutReason(store.Reason{ID: "t", Created: now, Expires: now.Add(time.Minute), Text: "x", Folder: s.dir, Target: target})
		if code := SSH(s.env, []string{"gh"}); code != 0 {
			t.Errorf("target %s: exit %d %s", target, code, s.err)
		}
	}
}

func TestSSHStdoutUntouched(t *testing.T) {
	data := make([]byte, 64*1024)
	rand.Read(data)
	s := newSSH(t, config.Enforce, `sh -c "$lc"; cat "$BLOB"`)
	blob := filepath.Join(t.TempDir(), "blob")
	os.WriteFile(blob, data, 0o644)
	s.env.Env = append(os.Environ(), "BLOB="+blob)
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 {
		t.Fatalf("exit %d: %s", code, s.err)
	}
	if !bytes.Equal(s.out.Bytes(), data) {
		t.Fatalf("stdout differs")
	}
}

func TestSSHFastExitWaitFromMark(t *testing.T) {
	// LocalCommand runs, then ssh exits at once, before the poll sees the mark
	s := newSSH(t, config.Enforce, `sleep 0.4; sh -c "$lc"; exit 0`)
	s.reason(t)
	SSH(s.env, []string{"git@github.com"})
	e := s.entries(t)
	if w := e[len(e)-1].WaitMS; w < 300 {
		t.Fatalf("wait %d ms, want the time until the mark", w)
	}
}

func TestSSHResolveDoesNotWaitForHeldStdout(t *testing.T) {
	s := newSSH(t, config.LogOnly, "exit 0")
	os.WriteFile(filepath.Join(s.root, "holdG"), nil, 0o644)
	start := time.Now()
	SSH(s.env, []string{"git@github.com"})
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
		{[]string{"host", "-O", "check"}, "host", true},
		{[]string{"host", "-V"}, "host", true},
		{[]string{"host", "-p", "2222", "ls"}, "host", false},
		{[]string{"host", "ls", "-V"}, "host", false},             // the remote command's -V
		{[]string{"-p", "22", "host", "--", "-V"}, "host", false}, // after --: the command
		{[]string{"-o", "SendEnv=GIT_PROTOCOL", "git@github.com", "git-upload-pack 'x.git'"}, "git@github.com", false},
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
	get := s.env.Getenv
	s.env.Getenv = func(k string) string {
		if k == "BLUESLIP_BYPASS" {
			return "1"
		}
		return get(k)
	}
	s.env.Proc = fakeProc{anc: []procinfo.Proc{{PID: 3, Name: "zsh"}, {PID: 2, Name: "Terminal"}}, tty: true}
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 {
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
	s := newSSH(t, config.Enforce, `sh -c "$lc" >/dev/null 2>&1 || true; echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.conn(`echo "git@github.com: Permission denied (publickey)." >&2; exit 255`)
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com"}); code != 255 || s.lastOutcome(t) != "failed" {
		t.Fatalf("exit %d outcome %s", code, s.lastOutcome(t))
	}
}

// Claude Code runs commands through "zsh -c source <snapshot> && …": the
// notice and the log must show the command itself, not that wrapper.
var claudeShell = procinfo.Proc{PID: 10, Name: "zsh", Args: []string{"/bin/zsh", "-c", "source /Users/me/.claude/shell-snapshots/snapshot-zsh-1.sh && eval 'ssh …'"}}

func TestSSHNoticeShowsRealCommand(t *testing.T) {
	s := newSSH(t, config.Enforce, authThenSleep)
	s.env.Proc = fakeProc{anc: []procinfo.Proc{claudeShell, {PID: 9, Name: "claude"}}}
	s.reason(t)
	SSH(s.env, []string{"git@github.com", "git-upload-pack 'x.git'"})
	if len(s.notes.posts) != 1 {
		t.Fatalf("posts %v", s.notes.posts)
	}
	p := s.notes.posts[0]
	if !strings.Contains(p, "ssh git@github.com git-upload-pack 'x.git'") || strings.Contains(p, "snapshot") || !strings.Contains(p, "push the spec") {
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
	if code := SSH(s.env, []string{"git@github.com"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	run := s.calls()[len(s.calls())-1]
	for _, want := range []string{"IdentityAgent=none", "PubkeyAuthentication=no", "ControlMaster=no", "PasswordAuthentication=no", "KbdInteractiveAuthentication=no", "ProxyJump=none", "ProxyCommand=none"} {
		if !strings.Contains(run, want) {
			t.Errorf("run %q lacks %s", run, want)
		}
	}
}

// refusedMux: the master refuses the session (ssh then can't log in, as the
// agent is off); without the reuse options it's a fresh login.
const refusedMux = `case " $* " in
  *" IdentityAgent=none "*) echo "mux_client_request_session: session request failed: Session open refused by peer" >&2; echo "git@github.com: Permission denied (publickey)." >&2; exit 255 ;;
esac
sh -c "$lc"; exit 0`

func TestSSHReusedRefusedNeedsReason(t *testing.T) {
	s := newSSH(t, config.Enforce, refusedMux)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	code := SSH(s.env, []string{"git@github.com"})
	if code != 80 || s.lastOutcome(t) != "no-reason" {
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
	code := SSH(s.env, []string{"git@github.com"})
	if code != 0 || s.lastOutcome(t) != "approved" {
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

// A master that fails mid-session may have run the command already: no retry.
func TestSSHReusedMasterFailureIsNotRetried(t *testing.T) {
	s := newSSH(t, config.Enforce, `echo "mux_client_request_session: read from master failed: Broken pipe" >&2; exit 255`)
	s.gconf(s.sock, socketAt(t))
	s.check("ok")
	s.reason(t)
	if code := SSH(s.env, []string{"git@github.com", "deploy"}); code != 255 {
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
