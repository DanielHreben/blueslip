package wrap

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/gate"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/runner"
	"github.com/DanielHreben/blueslip/internal/store"
)

// realBinary returns the configured path, or the first name on PATH that
// isn't this binary.
func realBinary(env Env, configured, name string) (string, error) {
	selfInfo, _ := os.Stat(env.Self)
	if configured != "" {
		fi, err := os.Stat(configured)
		if err != nil {
			return "", fmt.Errorf("real %s %s: %w", name, configured, err)
		}
		if selfInfo != nil && os.SameFile(fi, selfInfo) {
			return "", fmt.Errorf("real_%s %s is blueslip itself", strings.ReplaceAll(name, "-", "_"), configured)
		}
		return configured, nil
	}
	for _, dir := range filepath.SplitList(env.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
			continue
		}
		if selfInfo != nil && os.SameFile(fi, selfInfo) {
			continue
		}
		return p, nil
	}
	return "", fmt.Errorf("no real %s on PATH besides blueslip", name)
}

// depthVar marks the real program's environment, so a blueslip reached again
// from inside it (a misconfigured real_ssh, a copied binary on PATH) refuses
// instead of starting an endless chain.
const depthVar = "BLUESLIP_DEPTH"

func childEnv(env Env) []string {
	base := env.Env
	if base == nil {
		base = os.Environ()
	}
	return append(append([]string(nil), base...), depthVar+"=1")
}

// guard returns a setup fault that must stop the wrapper before anything runs.
func guard(env Env) error {
	if env.Getenv(depthVar) != "" {
		return fmt.Errorf("blueslip was called from inside itself (%s is set): real_ssh / real_ssh_keygen or PATH leads back to blueslip", depthVar)
	}
	return nil
}

func faultExit(env Env, err error) int {
	fmt.Fprintln(env.Stderr, gate.Message(gate.SetupError, gate.MsgArgs{Fault: err.Error()}))
	return 83
}

// keyFromPub reads a public key file: its fingerprint and name (the comment,
// else the file name). ok is false if the file isn't a public key.
func keyFromPub(path string) (name, fingerprint string, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return "", "", false
	}
	if comment == "" {
		comment = strings.TrimSuffix(filepath.Base(path), ".pub")
	}
	return comment, ssh.FingerprintSHA256(pub), true
}

// gitTop is the repo's top level for dir, or dir itself.
func gitTop(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.WaitDelay = 500 * time.Millisecond
	if out, err := cmd.Output(); err == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			return canon(top)
		}
	}
	return canon(dir)
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// setCommand records the command the request is for (the log keeps up to 300 characters).
func (r *request) setCommand(c string) {
	if rs := []rune(c); len(rs) > 300 {
		c = string(rs[:300]) + "…"
	}
	r.command = c
}

// gitCommand is the nearest git ancestor's command line, if any.
func gitCommand(anc []procinfo.Proc) string {
	for _, p := range anc {
		if p.Name == "git" || (len(p.Args) > 0 && filepath.Base(p.Args[0]) == "git") {
			if len(p.Args) > 0 {
				return strings.Join(p.Args, " ")
			}
			return "git"
		}
	}
	return ""
}

// request carries one request through the shared steps.
type request struct {
	env     Env
	op      string // "ssh" or "sign"
	folder  string
	target  string
	key, fp string
	app     string
	anc     []procinfo.Proc
	command string
	faults  []string
	facts   gate.Facts
	reason  *store.Reason
	start   time.Time
}

func newRequest(env Env, op string) *request {
	r := &request{env: env, op: op, start: env.Now()}
	r.facts.Mode = env.Cfg.Mode
	if env.CfgErr != nil {
		r.faults = append(r.faults, env.CfgErr.Error())
	}
	r.facts.Bypass = env.Getenv("BLUESLIP_BYPASS") == "1"
	anc, err := env.Proc.Ancestors(env.PPID)
	if err != nil {
		r.faults = append(r.faults, "can't read the calling processes: "+err.Error())
	}
	r.anc = anc
	r.app, r.facts.OwnerTerminal = procinfo.Classify(anc, env.Proc.HasTTY(), env.Cfg.AgentApps, env.Cfg.TerminalApps)
	return r
}

func (r *request) fault(format string, a ...any) {
	r.faults = append(r.faults, fmt.Sprintf(format, a...))
}

// matchReason looks up a reason for any of the targets.
func (r *request) matchReason(targets ...string) {
	if r.env.Store == nil {
		return
	}
	for _, t := range targets {
		got, err := r.env.Store.MatchReason(r.folder, r.key, t, r.env.Now())
		if err != nil {
			r.fault("%v", err)
			return
		}
		if got != nil {
			r.reason = got
			r.facts.Reason = got
			return
		}
	}
}

// decide fills the setup fault and returns the decision.
func (r *request) decide() gate.Decision {
	r.facts.SetupFault = strings.Join(r.faults, "; ")
	return gate.Decide(r.facts)
}

func (r *request) notice() {
	text := ""
	if r.reason != nil {
		text = r.reason.Text
	}
	n := notify.Notice(notify.Request{
		Key: r.key, Target: r.target, App: r.app, Folder: r.folder,
		Command: r.command, Reason: text, Signing: r.op == "sign",
	})
	if err := r.env.Notifier.Post(n); err != nil {
		fmt.Fprintf(r.env.Stderr, "blueslip: warning: couldn't post the notice: %v\n", err)
	}
}

// recentRefusals counts refusals and timeouts for this folder in the window.
func (r *request) recentRefusals() int {
	if r.env.Store == nil {
		return 0
	}
	entries, err := r.env.Store.Entries(r.env.Now().Add(-r.env.Cfg.EscalationWindow))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Folder == r.folder && (e.Outcome == string(gate.RefusedOrLocked) || e.Outcome == string(gate.TimedOut) || e.Outcome == string(gate.Escalated)) {
			n++
		}
	}
	return n
}

// afterRun maps a run's result to an outcome. authed means the program
// signalled a successful login (ssh's mark); later failures are then the
// work's, not the approval's.
func (r *request) afterRun(d gate.Decision, res runner.Result, authed bool) gate.Outcome {
	var o gate.Outcome
	switch {
	case res.Interrupted != nil:
		o = gate.Interrupted
	case res.TimedOut:
		o = gate.TimedOut
	case authed && d.Outcome != "":
		o = d.Outcome
	case authed:
		o = gate.Approved
	case res.Exit != 0 && runner.RefusedByAgent(res.StderrTail):
		o = gate.RefusedOrLocked
	case res.Exit != 0 && (d.Outcome == "" || d.Outcome == gate.WouldRefuse):
		o = gate.Failed
	case d.Outcome != "":
		o = d.Outcome
	default:
		o = gate.Approved
	}
	if r.env.Cfg.Mode != config.Enforce || (o != gate.RefusedOrLocked && o != gate.TimedOut) {
		return o // only a refusal can escalate; don't read the log otherwise
	}
	return gate.AfterRun(r.recentRefusals(), r.env.Cfg.EscalationThreshold, o, r.env.Cfg.Mode)
}

// finish logs the request, prints the message and returns the exit code.
func (r *request) finish(o gate.Outcome, res runner.Result) int {
	e := store.Entry{
		Time: r.start, ID: newID(), Mode: string(r.env.Cfg.Mode), Op: r.op, Target: r.target,
		Key: r.key, Fingerprint: r.fp, Backend: r.env.Backend.Name(), App: r.app, Folder: r.folder,
		Command: r.command, WaitMS: res.Wait.Milliseconds(), Outcome: string(o), Exit: res.Exit, Version: r.env.Version,
	}
	for _, p := range r.anc {
		e.Ancestors = append(e.Ancestors, p.Name)
	}
	if r.reason != nil {
		e.Reason, e.ReasonID = r.reason.Text, r.reason.ID
	}
	code, own := gate.ExitCode(o)
	if own {
		e.Exit = code
	}
	if r.env.Store != nil {
		if err := r.env.Store.Append(e); err != nil {
			fmt.Fprintf(r.env.Stderr, "blueslip: warning: couldn't write the log: %v\n", err)
		}
	}
	if msg := gate.Message(o, gate.MsgArgs{Key: r.key, Target: r.target, Fault: r.facts.SetupFault, Limit: r.env.Cfg.ApprovalLimit}); msg != "" {
		fmt.Fprintln(r.env.Stderr, msg)
	}
	if own {
		return code
	}
	return res.Exit
}

func (r *request) run(path string, args []string, d gate.Decision, approved <-chan struct{}) (runner.Result, error) {
	limit := time.Duration(0)
	if d.Limit {
		limit = r.env.Cfg.ApprovalLimit
	}
	return runner.Run(context.Background(), path, args, childEnv(r.env), r.env.Stdio, limit, approved)
}

// bypass runs the real program untouched for the owner's own terminal when
// BLUESLIP_BYPASS=1, with a best-effort log line. ok is false when bypass
// doesn't apply (not set, or not the owner's terminal).
func bypass(env Env, op, path string, args []string) (code int, ok bool) {
	if env.Getenv("BLUESLIP_BYPASS") != "1" {
		return 0, false
	}
	r := newRequest(env, op)
	if !r.facts.OwnerTerminal {
		return 0, false
	}
	r.folder = canon(env.Wd)
	res, err := runner.Run(context.Background(), path, args, childEnv(env), env.Stdio, 0, nil)
	if err != nil {
		return faultExit(env, err), true
	}
	return r.finish(gate.Bypassed, res), true
}

// passThrough runs the real program untouched and returns its exit code.
func passThrough(env Env, path string, args []string) int {
	res, err := runner.Run(context.Background(), path, args, childEnv(env), env.Stdio, 0, nil)
	if err != nil {
		fmt.Fprintf(env.Stderr, "blueslip: setup problem: can't run %s: %v. Run 'blueslip doctor'. Don't call ssh directly; tell the owner.\n", path, err)
		return 83
	}
	return res.Exit
}
