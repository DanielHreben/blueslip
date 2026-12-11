package wrap

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/store"
)

func signArgs(h *harness, key string) []string {
	f := filepath.Join(h.dir, "msg")
	os.WriteFile(f, []byte("x"), 0o644)
	return []string{"-Y", "sign", "-n", "git", "-f", key, f}
}

func TestSignVerifyPassThrough(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	if code := Sign(h.env, []string{"-Y", "verify", "-n", "git"}); code != 0 {
		t.Fatalf("exit %d: %s", code, h.err)
	}
	if !h.wasCalled() || len(h.entries(t)) != 0 {
		t.Fatalf("called=%v entries=%d", h.wasCalled(), len(h.entries(t)))
	}
}

func TestSignKeyFileOtherAgentNotGated(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	get := h.env.Getenv
	h.env.Getenv = func(k string) string {
		if k == "SSH_AUTH_SOCK" {
			return ""
		}
		return get(k)
	}
	if code := Sign(h.env, signArgs(h, h.keyFile)); code != 0 || h.lastOutcome(t) != "not-gated" {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
}

func TestSignOtherAgentNotGated(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	get := h.env.Getenv
	h.env.Getenv = func(k string) string {
		if k == "SSH_AUTH_SOCK" {
			return "/elsewhere.sock"
		}
		return get(k)
	}
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 0 || h.lastOutcome(t) != "not-gated" {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
}

func TestSignEnforceNoReason(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	code := Sign(h.env, signArgs(h, h.pubFile))
	if code != 80 || h.wasCalled() || h.lastOutcome(t) != "no-reason" {
		t.Fatalf("exit %d called %v outcome %s", code, h.wasCalled(), h.lastOutcome(t))
	}
	if !strings.Contains(h.err.String(), "not a fault") || !strings.Contains(h.err.String(), "work-key") {
		t.Errorf("stderr %q", h.err)
	}
	if len(h.notes.posts) != 0 {
		t.Errorf("notice posted")
	}
}

func TestSignLogOnlyWouldRefuse(t *testing.T) {
	h := newHarness(t, config.LogOnly, "exit 0")
	code := Sign(h.env, signArgs(h, h.pubFile))
	if code != 0 || !h.wasCalled() || h.lastOutcome(t) != "would-refuse" || len(h.notes.posts) != 1 {
		t.Fatalf("exit %d called %v outcome %s notes %v", code, h.wasCalled(), h.lastOutcome(t), h.notes.posts)
	}
}

func TestSignWithReasonApproved(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.reason(t)
	code := Sign(h.env, signArgs(h, h.pubFile))
	if code != 0 || h.lastOutcome(t) != "approved" {
		t.Fatalf("exit %d outcome %s: %s", code, h.lastOutcome(t), h.err)
	}
	e := h.entries(t)[0]
	if e.Reason != "push the spec" || e.Key != "work-key" || e.App != "claude" || e.Op != "sign" || e.Folder != h.dir || e.Mode != "enforce" {
		t.Errorf("entry %+v", e)
	}
	if len(h.notes.posts) != 1 || !strings.Contains(h.notes.posts[0], "work-key → commit signature | claude · repo") || !strings.Contains(h.notes.posts[0], "push the spec") {
		t.Errorf("notes %v", h.notes.posts)
	}
}

func TestSignRefused(t *testing.T) {
	h := newHarness(t, config.Enforce, "echo 'Couldn'\\''t sign message (signer): agent refused operation' >&2; exit 255")
	h.reason(t)
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 81 || h.lastOutcome(t) != "refused-or-locked" {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
}

func TestSignTimesOut(t *testing.T) {
	h := newHarness(t, config.Enforce, "sleep 30")
	h.env.Cfg.ApprovalLimit = 300 * time.Millisecond
	h.reason(t)
	start := time.Now()
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 82 || h.lastOutcome(t) != "timed-out" {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestSignInvalidConfigEnforce(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.CfgErr = errors.New("config x: mode \"sometimes\" is not log-only or enforce")
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 83 || h.wasCalled() {
		t.Fatalf("exit %d called %v", code, h.wasCalled())
	}
	if !strings.Contains(h.err.String(), "sometimes") || !strings.Contains(h.err.String(), "blueslip doctor") {
		t.Errorf("stderr %q", h.err)
	}
}

func TestSignInvalidConfigLogOnlyPassesThrough(t *testing.T) {
	h := newHarness(t, config.LogOnly, "exit 0")
	h.env.CfgErr = errors.New("config broken")
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 0 || !h.wasCalled() || h.lastOutcome(t) != "setup-error-allowed" {
		t.Fatalf("exit %d called %v outcome %s", code, h.wasCalled(), h.lastOutcome(t))
	}
	if !strings.Contains(h.err.String(), "warning") {
		t.Errorf("stderr %q", h.err)
	}
}

func TestSignNoStoreEnforce(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Store = nil
	h.env.CfgErr = errors.New("can't write in /nope")
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 83 {
		t.Fatalf("exit %d", code)
	}
}

func TestSignEscalates(t *testing.T) {
	h := newHarness(t, config.Enforce, "echo 'agent refused operation' >&2; exit 255")
	h.reason(t)
	for i := 0; i < 2; i++ {
		h.st.Append(store.Entry{Time: time.Now(), Folder: h.dir, Outcome: "refused-or-locked"})
	}
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 84 || h.lastOutcome(t) != "escalated" {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
}

func TestSignStdoutUntouched(t *testing.T) {
	data := make([]byte, 64*1024)
	rand.Read(data)
	h := newHarness(t, config.Enforce, "cat "+filepath.Join(os.TempDir(), "x")+" >/dev/null 2>&1; cat \"$BLOB\"")
	blob := filepath.Join(t.TempDir(), "blob")
	os.WriteFile(blob, data, 0o644)
	h.reason(t)
	h.env.Env = append(os.Environ(), "BLOB="+blob)
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 0 {
		t.Fatalf("exit %d: %s", code, h.err)
	}
	if !bytes.Equal(h.out.Bytes(), data) {
		t.Fatalf("stdout differs: %d bytes vs %d", h.out.Len(), len(data))
	}
}

func TestSignInterruptedIsLogged(t *testing.T) {
	h := newHarness(t, config.Enforce, "sleep 30")
	h.reason(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	code := Sign(h.env, signArgs(h, h.pubFile))
	if h.lastOutcome(t) != "interrupted" || code != 128+int(syscall.SIGTERM) {
		t.Fatalf("exit %d outcome %s", code, h.lastOutcome(t))
	}
}

type countingStore struct {
	store.Store
	entriesCalls int
}

func (c *countingStore) Entries(since time.Time) ([]store.Entry, error) {
	c.entriesCalls++
	return c.Store.Entries(since)
}

func TestApprovedRequestDoesNotReadTheLog(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.reason(t)
	cs := &countingStore{Store: h.st}
	h.env.Store = cs
	Sign(h.env, signArgs(h, h.pubFile))
	if cs.entriesCalls != 0 {
		t.Fatalf("read the log %d times for an approved request", cs.entriesCalls)
	}
}

func TestSignFaultsJoinedLikeSSH(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.reason(t)
	h.env.Cfg.RealSSHKeygen = "/no/such/ssh-keygen"
	h.env.Cfg.RealSSHKeygen = filepath.Join(h.dir, "not-executable")
	os.WriteFile(h.env.Cfg.RealSSHKeygen, []byte("x"), 0o644)
	Sign(h.env, signArgs(h, h.pubFile))
	if strings.Contains(h.err.String(), "[") {
		t.Fatalf("fault formatted as a Go slice: %s", h.err)
	}
}

func TestSignBypassSkipsEverything(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Proc = fakeProc{anc: []procinfo.Proc{{PID: 3, Name: "git"}, {PID: 2, Name: "Terminal"}}, tty: true}
	get := h.env.Getenv
	h.env.Getenv = func(k string) string {
		if k == "BLUESLIP_BYPASS" {
			return "1"
		}
		return get(k)
	}
	h.env.CfgErr = errors.New("broken config")
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 0 || h.lastOutcome(t) != "bypassed" {
		t.Fatalf("exit %d outcome %s: %s", code, h.lastOutcome(t), h.err)
	}
}

func TestIDsAreLong(t *testing.T) {
	if id := newID(); len(id) != 16 {
		t.Fatalf("id %q", id)
	}
}

func TestSignPrivateKeyPathIsGated(t *testing.T) {
	// ssh-keygen -f <private path> still asks the agent when it holds the key
	h := newHarness(t, config.Enforce, "exit 0")
	if code := Sign(h.env, signArgs(h, h.keyFile)); code != 80 || h.wasCalled() {
		t.Fatalf("exit %d called %v: a private-key path skipped the reason check", code, h.wasCalled())
	}
}

func TestSignUsesPubBesidePath(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.reason(t)
	priv := strings.TrimSuffix(h.pubFile, ".pub")
	Sign(h.env, signArgs(h, priv))
	if e := h.entries(t); len(e) != 1 || e[0].Key != "work-key" || e[0].Fingerprint == "" {
		t.Fatalf("entries %+v", e)
	}
}

func TestRealBinaryRejectsSelf(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Self = h.env.Cfg.RealSSHKeygen
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 83 || h.wasCalled() {
		t.Fatalf("exit %d called %v", code, h.wasCalled())
	}
}

func TestNestedWrapperRefused(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.reason(t)
	get := h.env.Getenv
	h.env.Getenv = func(k string) string {
		if k == "BLUESLIP_DEPTH" {
			return "1"
		}
		return get(k)
	}
	if code := Sign(h.env, signArgs(h, h.pubFile)); code != 83 || h.wasCalled() {
		t.Fatalf("exit %d called %v", code, h.wasCalled())
	}
}

func TestChildGetsDepth(t *testing.T) {
	h := newHarness(t, config.Enforce, `echo "depth=$BLUESLIP_DEPTH" >> "$(dirname "$0")/called"`)
	h.reason(t)
	Sign(h.env, signArgs(h, h.pubFile))
	b, _ := os.ReadFile(h.called)
	if !strings.Contains(string(b), "depth=1") {
		t.Fatalf("child env: %s", b)
	}
}

func TestSignNoticeShowsGitCommand(t *testing.T) {
	h := newHarness(t, config.Enforce, "exit 0")
	h.env.Proc = fakeProc{anc: []procinfo.Proc{{PID: 11, Name: "git", Args: []string{"git", "commit", "-m", "retune limits"}}, claudeShell, {PID: 9, Name: "claude"}}}
	h.reason(t)
	Sign(h.env, signArgs(h, h.pubFile))
	if len(h.notes.posts) != 1 || !strings.Contains(h.notes.posts[0], "git commit -m retune limits") || !strings.Contains(h.notes.posts[0], "commit signature") {
		t.Fatalf("notice %v", h.notes.posts)
	}
}
