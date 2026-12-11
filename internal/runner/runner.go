// Package runner runs the real ssh or ssh-keygen with the approval limit.
package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Stdio is what the program reads and writes. Nil fields mean this process's own.
type Stdio struct {
	In       io.Reader
	Out, Err io.Writer
}

// Result is how the run went.
type Result struct {
	Exit        int
	Approved    bool
	TimedOut    bool
	Wait        time.Duration // start to approval
	StderrTail  string        // the last 4 KiB of stderr
	Interrupted os.Signal     // set when blueslip was signalled and passed it on
}

const tailSize = 4096

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailSize {
		t.buf = t.buf[len(t.buf)-tailSize:]
	}
	t.mu.Unlock()
	return len(p), nil
}

// hasTerminal reports whether this process has a controlling terminal.
func hasTerminal() bool {
	f, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// terminalCheck is swapped in tests that need a fixed answer.
var terminalCheck = hasTerminal

// Run starts path with args. Approval is approved closing, or, when approved
// is nil, the program exiting. If neither happens within limit (0: no limit),
// the program is stopped (SIGTERM, then SIGKILL after 2 s). Once approved, Run
// waits without a limit. SIGINT, SIGTERM and SIGHUP sent to blueslip are passed
// on to the program, which is then stopped the same way.
//
// Without a terminal the program gets its own process group, so a timeout
// stops everything it started. With a terminal it stays in Blue Slip's
// (foreground) group, so it can still use the terminal.
func Run(ctx context.Context, path string, args, env []string, io_ Stdio, limit time.Duration, approved <-chan struct{}) (Result, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout = io_.In, io_.Out
	if cmd.Stdin == nil {
		cmd.Stdin = os.Stdin
	}
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	errOut := io_.Err
	if errOut == nil {
		errOut = os.Stderr
	}
	t := &tail{}
	cmd.Stderr = io.MultiWriter(errOut, t)
	// a daemonised child (ssh -v's ControlPersist master) may hold stderr open
	cmd.WaitDelay = 500 * time.Millisecond
	ownGroup := limit > 0 && !terminalCheck()
	if ownGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	sigs := make(chan os.Signal, 1)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) { // nohup and background jobs: keep ignoring, as ssh would
			signal.Notify(sigs, s)
		}
	}
	defer signal.Stop(sigs)

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	kill := func(sig syscall.Signal) {
		if ownGroup {
			syscall.Kill(-cmd.Process.Pid, sig)
		} else {
			cmd.Process.Signal(sig)
		}
	}
	stop := func(first syscall.Signal) error {
		kill(first)
		select {
		case err := <-done:
			if ownGroup {
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // anything the group left behind
			}
			return err
		case <-time.After(2 * time.Second):
			kill(syscall.SIGKILL)
			return <-done
		}
	}

	var res Result
	var timer <-chan time.Time
	if limit > 0 {
		tm := time.NewTimer(limit)
		defer tm.Stop()
		timer = tm.C
	}
	var werr error
wait:
	for {
		select {
		case <-approved:
			res.Approved, res.Wait = true, time.Since(start)
			approved, timer = nil, nil
		case werr = <-done:
			if !res.Approved {
				res.Wait = time.Since(start)
				if approved == nil {
					res.Approved = true
				}
			}
			break wait
		case <-timer:
			res.TimedOut, res.Wait = true, time.Since(start)
			werr = stop(syscall.SIGTERM)
			break wait
		case sig := <-sigs:
			res.Interrupted = sig
			if !res.Approved {
				res.Wait = time.Since(start)
			}
			werr = stop(sig.(syscall.Signal))
			break wait
		}
	}
	res.StderrTail = string(t.bytes())
	res.Exit = cmd.ProcessState.ExitCode()
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		res.Exit = 128 + int(ws.Signal())
	}
	var ee *exec.ExitError
	if werr != nil && !errors.As(werr, &ee) && !errors.Is(werr, exec.ErrWaitDelay) {
		return res, werr
	}
	return res, nil
}

// RefusedByAgent reports whether stderr says the key agent didn't sign. A
// server rejecting the key ("Permission denied (publickey)") alone is not
// the owner refusing.
func RefusedByAgent(stderrTail string) bool {
	return strings.Contains(stderrTail, "agent refused operation")
}
