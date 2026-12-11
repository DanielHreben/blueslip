package runner

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

func run(t *testing.T, script string, limit time.Duration, approved <-chan struct{}) (Result, string) {
	t.Helper()
	var out, errb bytes.Buffer
	r, err := Run(context.Background(), "/bin/sh", []string{"-c", script}, nil, Stdio{Out: &out, Err: &errb}, limit, approved)
	if err != nil {
		t.Fatal(err)
	}
	return r, out.String()
}

func TestRunApprovedOnExit(t *testing.T) {
	r, out := run(t, "echo out; echo err >&2; exit 3", time.Second, nil)
	if r.Exit != 3 || !r.Approved || r.TimedOut || out != "out\n" || r.StderrTail != "err\n" {
		t.Fatalf("got %+v out=%q", r, out)
	}
}

func TestRunTimesOut(t *testing.T) {
	noTerminal(t)
	start := time.Now()
	r, _ := run(t, "sleep 30.11 & sleep 30.11; wait", 300*time.Millisecond, nil)
	if !r.TimedOut || r.Approved {
		t.Fatalf("got %+v", r)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	// the whole group is gone: no sleep 30 left from this test
	if out, _ := exec.Command("pgrep", "-f", "^sleep 30.11$").Output(); len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("left behind: %s", out)
	}
}

func TestRunApprovedChannel(t *testing.T) {
	ch := make(chan struct{})
	go func() { time.Sleep(100 * time.Millisecond); close(ch) }()
	r, _ := run(t, "sleep 0.5; exit 0", 200*time.Millisecond, ch)
	if r.TimedOut || !r.Approved || r.Exit != 0 {
		t.Fatalf("got %+v", r)
	}
	if r.Wait < 50*time.Millisecond || r.Wait > 400*time.Millisecond {
		t.Errorf("wait %s", r.Wait)
	}
}

func TestRunExitBeforeApproval(t *testing.T) {
	ch := make(chan struct{})
	r, _ := run(t, "echo 'sign_and_send_pubkey: signing failed: agent refused operation' >&2; exit 255", time.Second, ch)
	if r.Approved || r.TimedOut || r.Exit != 255 || !RefusedByAgent(r.StderrTail) {
		t.Fatalf("got %+v", r)
	}
}

func TestStderrTailKeepsLast4K(t *testing.T) {
	r, _ := run(t, "head -c 10000 /dev/zero | tr '\\0' a >&2; echo END >&2", time.Second, nil)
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
	r, _ := run(t, "sleep 0.3; exit 255", 2*time.Second, ch)
	if r.Wait < 250*time.Millisecond {
		t.Errorf("refusal wait %s, want the time until exit", r.Wait)
	}
	r, _ = run(t, "sleep 30", 300*time.Millisecond, make(chan struct{}))
	if r.Wait < 300*time.Millisecond {
		t.Errorf("timeout wait %s, want at least the limit", r.Wait)
	}
}

func TestRunDoesNotWaitForHeldStderr(t *testing.T) {
	start := time.Now()
	// a background child keeps stderr open, like a daemonised ssh -v master
	r, _ := run(t, "(sleep 5 >&2 &); exit 0", 0, nil)
	if took := time.Since(start); took > 2*time.Second || r.Exit != 0 {
		t.Fatalf("took %s, exit %d", took, r.Exit)
	}
}

func TestRunInterruptedForwardsSignal(t *testing.T) {
	noTerminal(t)
	go func() {
		time.Sleep(300 * time.Millisecond)
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	start := time.Now()
	r, _ := run(t, "sleep 30.12", time.Minute, make(chan struct{}))
	if r.Interrupted != syscall.SIGTERM {
		t.Fatalf("got %+v", r)
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if out, _ := exec.Command("pgrep", "-f", "^sleep 30.12$").Output(); len(bytes.TrimSpace(out)) > 0 {
		t.Errorf("child left behind: %s", out)
	}
}

// TestRunKeepsTerminalForeground runs the runner under a pseudo-terminal (via
// script(1)) with a limit; the child must be able to change terminal modes
// after approval instead of being stopped by SIGTTOU.
func TestRunKeepsTerminalForeground(t *testing.T) {
	if os.Getenv("RUNNER_PTY_HELPER") == "1" {
		r, err := Run(context.Background(), "/bin/sh", []string{"-c", "stty raw; stty -raw; echo PTY-OK"}, nil, Stdio{}, 5*time.Second, nil)
		if err != nil || r.Exit != 0 {
			os.Exit(3)
		}
		os.Exit(0)
	}
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("no script(1)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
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
	old := terminalCheck
	terminalCheck = func() bool { return false }
	t.Cleanup(func() { terminalCheck = old })
}

func TestRunKeepsIgnoredSignalsIgnored(t *testing.T) {
	signal.Ignore(syscall.SIGHUP)
	defer signal.Reset(syscall.SIGHUP)
	go func() {
		time.Sleep(200 * time.Millisecond)
		syscall.Kill(os.Getpid(), syscall.SIGHUP)
	}()
	r, out := run(t, "sleep 0.6; echo alive", time.Minute, nil)
	if r.Interrupted != nil || r.Exit != 0 || out != "alive\n" {
		t.Fatalf("an ignored SIGHUP stopped the program: %+v %q", r, out)
	}
}
