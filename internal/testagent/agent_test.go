package testagent

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

var signed = []byte("data to sign") //nolint:gochecknoglobals // fixed test input

// fakeTB records what a helper reports, and keeps its cleanups for the test to run.
type fakeTB struct {
	testing.TB

	fatal    string
	errs     []string
	cleanups []func()
}

func (f *fakeTB) Fatal(args ...any) {
	f.fatal = fmt.Sprint(args...)
	runtime.Goexit()
}

func (f *fakeTB) Error(args ...any) { f.errs = append(f.errs, fmt.Sprint(args...)) }

func (f *fakeTB) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }

// runCleanups runs the cleanups, last first.
func (f *fakeTB) runCleanups() {
	for _, fn := range slices.Backward(f.cleanups) {
		fn()
	}
}

// run calls fn where a Fatal can stop it, and waits for it.
func run(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	<-done
}

// dial connects a client to the agent at socket.
func dial(t *testing.T, socket string) agent.ExtendedAgent {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeConn(c) })
	return agent.NewClient(c)
}

func otherKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return sshPub
}

func TestApproveSigns(t *testing.T) {
	a := Start(t, Approve)
	c := dial(t, a.Socket)
	keys, err := c.List()
	if err != nil || len(keys) != 1 || keys[0].Comment != "test-key" {
		t.Fatalf("keys %v, %v", keys, err)
	}
	sig, err := c.Sign(a.Pub, signed)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Pub.Verify(signed, sig); err != nil {
		t.Fatalf("bad signature: %v", err)
	}
	if _, err = c.Sign(otherKey(t), signed); err == nil {
		t.Fatal("signed with a key it doesn't hold")
	}
	if n := a.SignRequests(); n != 2 {
		t.Fatalf("%d sign requests", n)
	}
	line, err := os.ReadFile(a.PubFile)
	if err != nil || !strings.HasSuffix(string(line), " test-key\n") {
		t.Fatalf("public key file %q, %v", line, err)
	}
}

func TestRefuseFails(t *testing.T) {
	a := Start(t, Refuse)
	if _, err := dial(t, a.Socket).Sign(a.Pub, signed); err == nil {
		t.Fatal("refusing agent signed")
	}
	if a.SignRequests() != 1 {
		t.Fatalf("%d sign requests", a.SignRequests())
	}
}

// waitFor polls until ok, or fails the test after a few seconds.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestHangAnswersOnlyWhenStopped(t *testing.T) {
	f := &fakeTB{TB: t}
	var a *Agent
	run(func() { a = startIn(f, Hang, "/tmp", rand.Reader) })
	c := dial(t, a.Socket)
	answered := make(chan error, 1)
	go func() {
		_, err := c.Sign(a.Pub, signed)
		answered <- err
	}()
	waitFor(t, func() bool { return a.SignRequests() == 1 })
	select {
	case err := <-answered:
		t.Fatalf("answered before stop: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	f.runCleanups()
	if err := <-answered; err == nil {
		t.Fatal("hanging agent signed")
	}
	if _, err := os.Stat(filepath.Dir(a.Socket)); !os.IsNotExist(err) || len(f.errs) != 0 {
		t.Fatalf("folder left: %v, errors %v", err, f.errs)
	}
}

func TestGatedSignAndUnknownMode(t *testing.T) {
	pub, kr := newKeyring(t, rand.Reader)
	g := &gated{ExtendedAgent: kr, a: &Agent{}, mode: Approve}
	sig, err := g.Sign(pub, signed)
	if err != nil || pub.Verify(signed, sig) != nil {
		t.Fatalf("sign: %v", err)
	}
	g.mode = Hang + 1
	if _, err := g.Sign(pub, signed); err == nil || err.Error() != "unknown mode" {
		t.Fatalf("unknown mode: %v", err)
	}
}

// oddKey is a signer whose key type ssh doesn't know.
type oddKey struct{ crypto.Signer }

func (oddKey) Public() crypto.PublicKey { return "odd" }

func TestKeyringRejectsUnknownKeys(t *testing.T) {
	f := &fakeTB{TB: t}
	run(func() { keyringFor(f, oddKey{}) })
	if !strings.Contains(f.fatal, "unsupported key type") {
		t.Fatalf("fatal %q", f.fatal)
	}
}

// startFails runs startIn, which must stop with a Fatal that mentions want.
func startFails(t *testing.T, base string, random io.Reader, want string) {
	t.Helper()
	f := &fakeTB{TB: t}
	run(func() { startIn(f, Approve, base, random) })
	if !strings.Contains(f.fatal, want) {
		t.Fatalf("fatal %q, want %q", f.fatal, want)
	}
}

func TestStartFailures(t *testing.T) {
	startFails(t, "/tmp", iotest.ErrReader(errors.New("no randomness")), "no randomness")
	startFails(t, filepath.Join(t.TempDir(), "missing"), rand.Reader, "no such file")
	long := filepath.Join(t.TempDir(), strings.Repeat("x", 120))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	startFails(t, long, rand.Reader, "listen")
	// the agent's own folder comes out read-only, so the key file can't be written
	base := t.TempDir()
	old := syscall.Umask(0o277)
	defer syscall.Umask(old)
	startFails(t, base, rand.Reader, "permission denied")
}

func TestCleanupReportsErrors(t *testing.T) {
	f := &fakeTB{TB: t}
	var a *Agent
	run(func() { a = startIn(f, Approve, "/tmp", rand.Reader) })
	dir := filepath.Dir(a.Socket)
	//nolint:gosec // G302: read-only, so the key file in it can't be removed
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	f.runCleanups()
	//nolint:gosec // G302: the test's own folder, made writable again so it can be removed
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if len(f.errs) != 1 || !strings.Contains(f.errs[0], "permission denied") {
		t.Fatalf("errors %v", f.errs)
	}
}
