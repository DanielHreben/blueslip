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

const (
	tailSize       = 4096
	killGrace      = 2 * time.Second        // how long a stopped program gets between SIGTERM and SIGKILL
	stderrWaitTime = 500 * time.Millisecond // how long Wait lingers for a stderr that a child holds open
	signalExitBase = 128                    // shells report death by signal n as 128+n
)

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	t.buf = t.buf[max(0, len(t.buf)-tailSize):] // keep only the last tailSize bytes
	t.mu.Unlock()
	return len(p), nil
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}

// hasTerminal reports whether this process has a controlling terminal.
func hasTerminal() bool { return canOpen("/dev/tty") }

// canOpen reports whether the file at path can be opened for reading.
func canOpen(path string) bool {
	f, err := os.Open(path) //nolint:gosec // G304: the caller names a fixed device
	if err != nil {
		return false
	}
	_ = f.Close() //nolint:errcheck // read-only: the file was only opened to prove it can be
	return true
}

// terminalCheck is swapped in tests that need a fixed answer.
//
//nolint:gochecknoglobals // a test seam: tests can't give the test runner a terminal, or take it away
var terminalCheck = hasTerminal

// process is a started program and the way to stop it.
type process struct {
	cmd      *exec.Cmd
	done     chan error // receives the result of cmd.Wait
	ownGroup bool       // the program leads its own process group, and signals go to the whole group
}

func (p *process) signal(sig syscall.Signal) {
	if p.ownGroup {
		_ = syscall.Kill(-p.cmd.Process.Pid, sig) //nolint:errcheck // the group may already be gone
	} else {
		_ = p.cmd.Process.Signal(sig) //nolint:errcheck // the program may already be gone
	}
}

// stop sends first, then SIGKILL if the program is still there after killGrace.
func (p *process) stop(first syscall.Signal) error {
	p.signal(first)
	select {
	case err := <-p.done:
		if p.ownGroup {
			//nolint:errcheck // anything the group left behind; usually nothing is
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		}
		return err
	case <-time.After(killGrace):
		p.signal(syscall.SIGKILL)
		return <-p.done
	}
}

// waiter follows a running program until it ends, is approved, times out or is signalled.
type waiter struct {
	proc     *process
	start    time.Time
	approved <-chan struct{} // nil: the program exiting is the approval
	timer    <-chan time.Time
	sigs     <-chan os.Signal
	res      Result
}

// loop waits for the program to end (or to be stopped) and returns what Wait returned.
func (w *waiter) loop() error {
	for {
		select {
		case <-w.approved:
			w.res.Approved, w.res.Wait = true, time.Since(w.start)
			w.approved, w.timer = nil, nil
		case err := <-w.proc.done:
			w.exited()
			return err
		case <-w.timer:
			w.res.TimedOut, w.res.Wait = true, time.Since(w.start)
			return w.proc.stop(syscall.SIGTERM)
		case sig := <-w.sigs:
			return w.signalled(sig)
		}
	}
}

func (w *waiter) exited() {
	if w.res.Approved {
		return
	}
	w.res.Wait = time.Since(w.start)
	if w.approved == nil {
		w.res.Approved = true
	}
}

func (w *waiter) signalled(sig os.Signal) error {
	w.res.Interrupted = sig
	if !w.res.Approved {
		w.res.Wait = time.Since(w.start)
	}
	s, ok := sig.(syscall.Signal)
	if !ok {
		s = syscall.SIGTERM // only syscall signals are subscribed to
	}
	return w.proc.stop(s)
}

// command prepares path with the process's own standard streams standing in for nil ones, and
// returns it with the tail of its stderr.
func command(ctx context.Context, path string, args, env []string, stdio Stdio) (*exec.Cmd, *tail) {
	//nolint:gosec // G204: running the program the caller names, with its arguments, is this package's purpose
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout = stdio.In, stdio.Out
	if cmd.Stdin == nil {
		cmd.Stdin = os.Stdin
	}
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	errOut := stdio.Err
	if errOut == nil {
		errOut = os.Stderr
	}
	t := &tail{}
	cmd.Stderr = io.MultiWriter(errOut, t)
	// a daemonised child (ssh -v's ControlPersist master) may hold stderr open
	cmd.WaitDelay = stderrWaitTime
	return cmd, t
}

// notifySignals subscribes to the signals that are passed on to the program.
func notifySignals() chan os.Signal {
	sigs := make(chan os.Signal, 1)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) { // nohup and background jobs: keep ignoring, as ssh would
			signal.Notify(sigs, s)
		}
	}
	return sigs
}

// exitCode is the program's exit code, or 128 plus the signal that killed it.
func exitCode(ps *os.ProcessState) int {
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return signalExitBase + int(ws.Signal())
	}
	return ps.ExitCode()
}

// Run starts path with args. Approval is approved closing, or, when approved
// is nil, the program exiting. If neither happens within limit (0: no limit),
// the program is stopped (SIGTERM, then SIGKILL after 2 s). Once approved, Run
// waits without a limit. SIGINT, SIGTERM and SIGHUP sent to blueslip are passed
// on to the program, which is then stopped the same way.
//
// Without a terminal the program gets its own process group, so a timeout
// stops everything it started. With a terminal it stays in Blue Slip's
// (foreground) group, so it can still use the terminal.
func Run(
	ctx context.Context, path string, args, env []string, stdio Stdio, limit time.Duration, approved <-chan struct{},
) (Result, error) {
	cmd, t := command(ctx, path, args, env, stdio)
	ownGroup := limit > 0 && !terminalCheck()
	if ownGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	sigs := notifySignals()
	defer signal.Stop(sigs)

	start := time.Now()
	if err := cmd.Start(); err != nil {
		//nolint:wrapcheck // the error already names the program; callers print it as it is
		return Result{}, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	w := &waiter{proc: &process{cmd: cmd, done: done, ownGroup: ownGroup}, start: start, approved: approved, sigs: sigs}
	if limit > 0 {
		tm := time.NewTimer(limit)
		defer tm.Stop()
		w.timer = tm.C
	}
	werr := w.loop()
	res := w.res
	res.StderrTail = string(t.bytes())
	res.Exit = exitCode(cmd.ProcessState)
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
