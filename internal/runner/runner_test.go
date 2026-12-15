package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

//nolint:gocritic // unnamedResult: naming the results would trip nonamedreturns, which is on
func runScript(t *testing.T, script string, limit time.Duration, approved <-chan struct{}) (Result, string) {
	t.Helper()
	var out, errb bytes.Buffer
	stdio := Stdio{Out: &out, Err: &errb}
	r, err := Run(context.Background(), "/bin/sh", []string{"-c", script}, nil, stdio, limit, approved)
	if err != nil {
		t.Fatal(err)
	}
	return r, out.String()
}

func TestRunApprovedOnExit(t *testing.T) {
	r, out := runScript(t, "echo out; echo err >&2; exit 3", time.Second, nil)
	if r.Exit != 3 || !r.Approved || r.TimedOut || out != "out\n" || r.StderrTail != "err\n" {
		t.Fatalf("got %+v out=%q", r, out)
	}
}

func TestRunTimesOut(t *testing.T) {
	noTerminal(t)
	start := time.Now()
	sleep := uniqueSleep("11")
	r, _ := runScript(t, sleep+" & "+sleep+"; wait", 300*time.Millisecond, nil)
	if !r.TimedOut || r.Approved {
		t.Fatalf("got %+v", r)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	// the whole group is gone: no sleep left from this test
	if out := pgrep(t, "^"+sleep+"$"); len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("left behind: %s", out)
	}
}

func TestRunApprovedChannel(t *testing.T) {
	ch := make(chan struct{})
	go func() { time.Sleep(100 * time.Millisecond); close(ch) }()
	r, _ := runScript(t, "sleep 0.5; exit 0", 200*time.Millisecond, ch)
	if r.TimedOut || !r.Approved || r.Exit != 0 {
		t.Fatalf("got %+v", r)
	}
	if r.Wait < 50*time.Millisecond || r.Wait > 400*time.Millisecond {
		t.Errorf("wait %s", r.Wait)
	}
}

func TestRunExitBeforeApproval(t *testing.T) {
	ch := make(chan struct{})
	script := "echo 'sign_and_send_pubkey: signing failed: agent refused operation' >&2; exit 255"
	r, _ := runScript(t, script, time.Second, ch)
	if r.Approved || r.TimedOut || r.Exit != 255 || !RefusedByAgent(r.StderrTail) {
		t.Fatalf("got %+v", r)
	}
}

func TestStderrTailKeepsLast4K(t *testing.T) {
	r, _ := runScript(t, "head -c 10000 /dev/zero | tr '\\0' a >&2; echo END >&2", time.Second, nil)
	if len(r.StderrTail) != 4096 || !strings.HasSuffix(r.StderrTail, "END\n") {
		t.Fatalf("tail len %d", len(r.StderrTail))
	}
}

func TestRefusedByAgent(t *testing.T) {
	for s, want := range map[string]bool{
		"sign_and_send_pubkey: signing failed: agent refused operation": true,
		"git@github.com: Permission denied (publickey).":                false, // the server rejected the key
		"ssh: connect to host x port 22: Connection refused":            false,
	} {
		if RefusedByAgent(s) != want {
			t.Errorf("%q", s)
		}
	}
}

func TestRunWaitOnRefusalAndTimeout(t *testing.T) {
	ch := make(chan struct{})
	r, _ := runScript(t, "sleep 0.3; exit 255", 2*time.Second, ch)
	if r.Wait < 250*time.Millisecond {
		t.Errorf("refusal wait %s, want the time until exit", r.Wait)
	}
	r, _ = runScript(t, "sleep 30", 300*time.Millisecond, make(chan struct{}))
	if r.Wait < 300*time.Millisecond {
		t.Errorf("timeout wait %s, want at least the limit", r.Wait)
	}
}

func TestRunDoesNotWaitForHeldStderr(t *testing.T) {
	start := time.Now()
	// a background child keeps stderr open, like a daemonised ssh -v master
	r, _ := runScript(t, "(sleep 5 >&2 &); exit 0", 0, nil)
	if took := time.Since(start); took > 2*time.Second || r.Exit != 0 {
		t.Fatalf("took %s, exit %d", took, r.Exit)
	}
}

func TestRunInterruptedForwardsSignal(t *testing.T) {
	noTerminal(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		killSelf(t, syscall.SIGTERM)
	}()
	start := time.Now()
	sleep := uniqueSleep("12")
	r, _ := runScript(t, sleep, time.Minute, make(chan struct{}))
	if r.Interrupted != syscall.SIGTERM {
		t.Fatalf("got %+v", r)
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if out := pgrep(t, "^"+sleep+"$"); len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("child left behind: %s", out)
	}
}

// TestRunKeepsTerminalForeground runs the runner under a pseudo-terminal (via
// script(1)) with a limit; the child must be able to change terminal modes
// after approval instead of being stopped by SIGTTOU.
func TestRunKeepsTerminalForeground(t *testing.T) {
	if os.Getenv("RUNNER_PTY_HELPER") == "1" {
		runPTYHelper()
	}
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("no script(1)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	//nolint:gosec // G204: script(1) re-running this test binary, with fixed arguments
	cmd := exec.CommandContext(ctx, "script", "-q", "/dev/null", os.Args[0], "-test.run=^TestRunKeepsTerminalForeground$")
	cmd.Env = append(os.Environ(), "RUNNER_PTY_HELPER=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("hung under a terminal (child stopped?): %s", out)
	}
	if err != nil || !strings.Contains(string(out), "PTY-OK") {
		t.Fatalf("err %v: %s", err, out)
	}
}

// noTerminal makes Run behave as when no terminal is attached (own process
// group), whatever the test runner has.
func noTerminal(t *testing.T) {
	t.Helper()
	old := terminalCheck
	terminalCheck = func() bool { return false }
	t.Cleanup(func() { terminalCheck = old })
}

func TestRunKeepsIgnoredSignalsIgnored(t *testing.T) {
	signal.Ignore(syscall.SIGHUP)
	defer signal.Reset(syscall.SIGHUP)
	go func() {
		time.Sleep(200 * time.Millisecond)
		killSelf(t, syscall.SIGHUP)
	}()
	r, out := runScript(t, "sleep 0.6; echo alive", time.Minute, nil)
	if r.Interrupted != nil || r.Exit != 0 || out != "alive\n" {
		t.Fatalf("an ignored SIGHUP stopped the program: %+v %q", r, out)
	}
}

// uniqueSleep is a sleep of about 30 seconds whose command line no other test process shares, so
// pgrep finds only this one's, even with copies of the suite running at once (as mutation testing does).
func uniqueSleep(tag string) string {
	return fmt.Sprintf("sleep 30.%s%d", tag, os.Getpid())
}

// pgrep returns what pgrep -f prints for pattern; it exits 1, printing nothing, when no process matches.
func pgrep(t *testing.T, pattern string) []byte {
	t.Helper()
	//nolint:gosec // G204: a fixed program with a pattern the test chose
	out, err := exec.CommandContext(t.Context(), "pgrep", "-f", pattern).Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return out
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func killSelf(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Error(err)
	}
}

// runPTYHelper is the child half of TestRunKeepsTerminalForeground: it exits 0 when Run worked.
func runPTYHelper() {
	stdio := Stdio{}
	r, err := Run(context.Background(), "/bin/sh", []string{"-c", "stty raw; stty -raw; echo PTY-OK"}, nil, stdio,
		5*time.Second, nil)
	if err != nil || r.Exit != 0 {
		os.Exit(3) //nolint:revive // deep-exit: this helper runs only as the child, which reports by exit code
	}
	os.Exit(0) //nolint:revive // deep-exit: same as above
}

func TestCanOpen(t *testing.T) {
	if canOpen(filepath.Join(t.TempDir(), "missing")) || !canOpen(os.Args[0]) {
		t.Fatal("wrong answer")
	}
}

func TestRunCantStart(t *testing.T) {
	_, err := Run(context.Background(), filepath.Join(t.TempDir(), "missing"), nil, nil, Stdio{}, 0, nil)
	if err == nil {
		t.Fatal("no error for a missing program")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestRunReportsOutputErrors(t *testing.T) {
	var errb bytes.Buffer
	stdio := Stdio{Out: failingWriter{}, Err: &errb}
	_, err := Run(context.Background(), "/bin/sh", []string{"-c", "echo out"}, nil, stdio, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("got %v", err)
	}
}

// started starts name with args and returns it as a process, with its stdout.
func started(t *testing.T, name string, args ...string) (*process, *bufio.Reader) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...) //nolint:gosec // G204: programs the tests name
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return &process{cmd: cmd, done: done}, bufio.NewReader(out)
}

func TestStopKillsWhatIgnoresTERM(t *testing.T) {
	p, out := started(t, "/bin/sh", "-c", "trap '' TERM; echo ready; exec sleep 30.13")
	if line, err := out.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("got %q, %v", line, err)
	}
	start := time.Now()
	if err := p.stop(syscall.SIGTERM); err == nil {
		t.Error("no error for a killed program")
	}
	if took := time.Since(start); took < 2*time.Second {
		t.Errorf("stopped after %s, before the grace time", took)
	}
	if code := exitCode(p.cmd.ProcessState); code != signalExitBase+int(syscall.SIGKILL) {
		t.Errorf("exit %d", code)
	}
}

// otherSignal is an os.Signal that isn't a syscall.Signal.
type otherSignal struct{}

func (otherSignal) String() string { return "other" }
func (otherSignal) Signal()        {}

func TestSignalledByOtherSignalSendsTERM(t *testing.T) {
	p, _ := started(t, "sleep", "30.14")
	w := &waiter{proc: p, start: time.Now()}
	if err := w.signalled(otherSignal{}); err == nil {
		t.Error("no error for a stopped program")
	}
	code := exitCode(p.cmd.ProcessState)
	if code != signalExitBase+int(syscall.SIGTERM) || w.res.Interrupted != (otherSignal{}) {
		t.Fatalf("exit %d, %+v", code, w.res)
	}
}

// groupStarted starts script in its own process group, as Run does without a terminal, and waits
// for it to print "ready". The rest of the output of the script, and of anything it started, is
// left in the returned reader.
func groupStarted(t *testing.T, script string) (*process, *bufio.Reader, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", script) //nolint:gosec // G204: a script the test chose
	cmd.Stdout = w
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	if cerr := w.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL) //nolint:errcheck // the group is usually gone already
		_ = r.Close()                           //nolint:errcheck // read-only pipe
	})
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	br := bufio.NewReader(r)
	if line, err := br.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("got %q, %v", line, err)
	}
	return &process{cmd: cmd, done: done, ownGroup: true}, br, r
}

// restOf reads the rest of the output, which ends once every process holding it has gone.
func restOf(t *testing.T, r *os.File, br *bufio.Reader) string {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(br)
	if err != nil {
		t.Fatalf("output still open, so a process is left: %v", err)
	}
	return string(b)
}

func TestSignalReachesTheWholeGroup(t *testing.T) {
	// the leader ignores TERM and waits for its child, which doesn't ignore it
	p, br, r := groupStarted(t, "sleep 30 & trap '' TERM; echo ready; wait; echo after")
	p.signal(syscall.SIGTERM)
	if out := restOf(t, r, br); out != "after\n" {
		t.Fatalf("got %q", out)
	}
}

func TestStopKillsWhatTheGroupLeftBehind(t *testing.T) {
	// the child ignores TERM; the leader doesn't
	p, br, r := groupStarted(t, "trap '' TERM; sleep 30 & trap - TERM; echo ready; wait")
	if err := p.stop(syscall.SIGTERM); err == nil {
		t.Error("no error for a stopped program")
	}
	if out := restOf(t, r, br); out != "" {
		t.Fatalf("got %q", out)
	}
}

func TestRunOwnGroupOnlyWithLimit(t *testing.T) {
	noTerminal(t)
	const script = "kill -s 0 -- -$$ 2>/dev/null && echo own || echo shared"
	for limit, want := range map[time.Duration]string{0: "shared\n", time.Minute: "own\n"} {
		if _, out := runScript(t, script, limit, nil); out != want {
			t.Errorf("limit %s: got %q, want %q", limit, out, want)
		}
	}
}

func TestCommandStreams(t *testing.T) {
	cmd, _ := command(t.Context(), "prog", nil, nil, Stdio{})
	if cmd.Stdin != os.Stdin || cmd.Stdout != os.Stdout {
		t.Errorf("nil streams: %v %v", cmd.Stdin, cmd.Stdout)
	}
	in := strings.NewReader("")
	var out, errb bytes.Buffer
	cmd, tl := command(t.Context(), "prog", nil, nil, Stdio{In: in, Out: &out, Err: &errb})
	if cmd.Stdin != in || cmd.Stdout != &out {
		t.Errorf("given streams: %v %v", cmd.Stdin, cmd.Stdout)
	}
	if _, err := cmd.Stderr.Write([]byte("e")); err != nil || errb.String() != "e" || string(tl.bytes()) != "e" {
		t.Errorf("stderr %q, tail %q, %v", errb.String(), tl.bytes(), err)
	}
}
