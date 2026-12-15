package wrap

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/gate"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/runner"
	"github.com/DanielHreben/blueslip/internal/store"
)

// realBinary returns the configured path, or the first name on PATH that
// isn't this binary.
func realBinary(env *Env, configured, name string) (string, error) {
	selfInfo, err := os.Stat(env.Self)
	if err != nil {
		selfInfo = nil // can't tell which file is this binary; nothing is skipped as "itself"
	}
	if configured != "" {
		return checkConfigured(configured, name, selfInfo)
	}
	return searchPath(env, name, selfInfo)
}

// checkConfigured vets a configured real_<name> path: it must exist and not be this binary.
func checkConfigured(configured, name string, selfInfo os.FileInfo) (string, error) {
	fi, err := os.Stat(configured)
	if err != nil {
		return "", fmt.Errorf("real %s %s: %w", name, configured, err)
	}
	if selfInfo != nil && os.SameFile(fi, selfInfo) {
		return "", fmt.Errorf("real_%s %s is blueslip itself", strings.ReplaceAll(name, "-", "_"), configured)
	}
	return configured, nil
}

// searchPath finds the first executable name on PATH that isn't this binary.
func searchPath(env *Env, name string, selfInfo os.FileInfo) (string, error) {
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

const (
	// exitSetup is the exit code for a setup problem (gate's exit code for gate.SetupError).
	exitSetup = 83
	// gitTopTimeout bounds `git rev-parse --show-toplevel`.
	gitTopTimeout = 2 * time.Second
	// waitDelay is how long a finished child's leftover grandchildren may hold its pipes.
	waitDelay = 500 * time.Millisecond
	// commandLogLimit is how many characters of the command the log keeps.
	commandLogLimit = 300
	// gitName is the git program, and the name of its process.
	gitName = "git"
	// bypassVar is set to "1" by the owner's terminal to skip the gate.
	bypassVar = "BLUESLIP_BYPASS"
)

// sayf writes a message for the owner or an agent. Printing can only fail when
// nobody is reading, and then there's nothing useful left to do.
func sayf(w io.Writer, format string, a ...any) {
	_, _ = fmt.Fprintf(w, format, a...) //nolint:errcheck // a message nobody can read; there's nothing left to do
}

func childEnv(env *Env) []string {
	base := env.Env
	if base == nil {
		base = os.Environ()
	}
	return append(append([]string(nil), base...), depthVar+"=1")
}

// guard returns a setup fault that must stop the wrapper before anything runs.
func guard(env *Env) error {
	if env.Getenv(depthVar) != "" {
		return fmt.Errorf(
			"blueslip was called from inside itself (%s is set): real_ssh / real_ssh_keygen or PATH leads back to blueslip",
			depthVar)
	}
	return nil
}

func faultExit(env *Env, err error) int {
	sayf(env.Stderr, "%s\n", gate.Message(gate.SetupError, gate.MsgArgs{Fault: err.Error()}))
	return exitSetup
}

// pubKey is a key's name (its comment, else its file name) and fingerprint.
type pubKey struct{ name, fingerprint string }

// keyFromPub reads a public key file. The bool is false if the file isn't a public key.
func keyFromPub(path string) (pubKey, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: reading the key file the caller names is the point
	if err != nil {
		return pubKey{}, false
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return pubKey{}, false
	}
	if comment == "" {
		comment = strings.TrimSuffix(filepath.Base(path), ".pub")
	}
	return pubKey{name: comment, fingerprint: ssh.FingerprintSHA256(pub)}, true
}

// gitTop is the repo's top level for dir, or dir itself.
func gitTop(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitTopTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gitName, "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay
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
	agent   backend.Backend // the guarded key agent the request would use, if any
}

// setCommand records the command the request is for (the log keeps up to 300 characters).
func (r *request) setCommand(c string) {
	if rs := []rune(c); len(rs) > commandLogLimit {
		c = string(rs[:commandLogLimit]) + "…"
	}
	r.command = c
}

// gitCommand is the nearest git ancestor's command line, if any.
func gitCommand(anc []procinfo.Proc) string {
	for _, p := range anc {
		if p.Name == gitName || (len(p.Args) > 0 && filepath.Base(p.Args[0]) == gitName) {
			if len(p.Args) > 0 {
				return strings.Join(p.Args, " ")
			}
			return gitName
		}
	}
	return ""
}

func newRequest(env *Env, op string) *request {
	r := &request{env: *env, op: op, start: env.Now()}
	r.facts.Mode = env.Cfg.Mode
	if env.CfgErr != nil {
		r.faults = append(r.faults, env.CfgErr.Error())
	}
	r.facts.Bypass = env.Getenv(bypassVar) == "1"
	anc, err := env.Proc.Ancestors(env.PPID)
	if err != nil {
		r.faults = append(r.faults, "can't read the calling processes: "+err.Error())
	}
	r.anc = anc
	r.app, r.facts.OwnerTerminal = procinfo.Classify(anc, env.Proc.HasTTY(), env.Cfg.AgentApps, env.Cfg.TerminalApps)
	return r
}

func (r *request) faultf(format string, a ...any) {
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
			r.faultf("%v", err)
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
	n := notify.Notice(&notify.Request{
		Key: r.key, Target: r.target, App: r.app, Folder: r.folder,
		Command: r.command, Reason: text, Agent: r.agentLabel(), Signing: r.op == "sign",
	})
	if err := r.env.Notifier.Post(n); err != nil {
		sayf(r.env.Stderr, "blueslip: warning: couldn't post the notice: %v\n", err)
	}
}

// agentLabel names the key agent for the notice, only when more than one is
// guarded: its back-end, and its socket too if another agent has the same back-end.
func (r *request) agentLabel() string {
	if r.agent == nil || len(r.env.Backends) < 2 {
		return ""
	}
	for _, b := range r.env.Backends {
		if b.Name() == r.agent.Name() && b.Socket() != r.agent.Socket() {
			return r.agent.Name() + " (" + r.agent.Socket() + ")"
		}
	}
	return r.agent.Name()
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
	for i := range entries {
		if entries[i].Folder == r.folder && isRefusal(entries[i].Outcome) {
			n++
		}
	}
	return n
}

// isRefusal says whether a logged outcome counts as a refusal for escalation.
func isRefusal(outcome string) bool {
	return outcome == string(gate.RefusedOrLocked) || outcome == string(gate.TimedOut) ||
		outcome == string(gate.Escalated)
}

// runOutcome maps a run's result to an outcome, before escalation.
func runOutcome(d gate.Decision, res runner.Result, authed bool) gate.Outcome {
	switch {
	case res.Interrupted != nil:
		return gate.Interrupted
	case res.TimedOut:
		return gate.TimedOut
	case authed:
		return decidedOrApproved(d)
	case res.Exit != 0 && runner.RefusedByAgent(res.StderrTail):
		return gate.RefusedOrLocked
	case res.Exit != 0 && (d.Outcome == "" || d.Outcome == gate.WouldRefuse):
		return gate.Failed
	}
	return decidedOrApproved(d)
}

// decidedOrApproved is the decision's own outcome, else approved.
func decidedOrApproved(d gate.Decision) gate.Outcome {
	if d.Outcome != "" {
		return d.Outcome
	}
	return gate.Approved
}

// afterRun maps a run's result to an outcome. authed means the program
// signalled a successful login (ssh's mark); later failures are then the
// work's, not the approval's.
func (r *request) afterRun(d gate.Decision, res runner.Result, authed bool) gate.Outcome {
	o := runOutcome(d, res, authed)
	if r.env.Cfg.Mode != config.Enforce || (o != gate.RefusedOrLocked && o != gate.TimedOut) {
		return o // only a refusal can escalate; don't read the log otherwise
	}
	return gate.AfterRun(r.recentRefusals(), r.env.Cfg.EscalationThreshold, o, r.env.Cfg.Mode)
}

// finish logs the request, prints the message and returns the exit code.
func (r *request) finish(o gate.Outcome, res runner.Result) int {
	e := store.Entry{
		Time: r.start, ID: newID(), Mode: string(r.env.Cfg.Mode), Op: r.op, Target: r.target,
		Key: r.key, Fingerprint: r.fp, App: r.app, Folder: r.folder,
		Command: r.command, WaitMS: res.Wait.Milliseconds(), Outcome: string(o), Exit: res.Exit, Version: r.env.Version,
	}
	if r.agent != nil {
		e.Backend, e.Socket = r.agent.Name(), r.agent.Socket()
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
			sayf(r.env.Stderr, "blueslip: warning: couldn't write the log: %v\n", err)
		}
	}
	args := gate.MsgArgs{Key: r.key, Target: r.target, Fault: r.facts.SetupFault, Limit: r.env.Cfg.ApprovalLimit}
	if msg := gate.Message(o, args); msg != "" {
		sayf(r.env.Stderr, "%s\n", msg)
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
	//nolint:wrapcheck // the runner's errors are reported by the callers as "can't run <program>: <err>"
	return runner.Run(context.Background(), path, args, childEnv(&r.env), r.env.Stdio, limit, approved)
}

// setupFailed records that the real program couldn't be started, and finishes the request.
func (r *request) setupFailed(path string, err error, res runner.Result) int {
	r.faultf("can't run %s: %v", path, err)
	r.facts.SetupFault = strings.Join(r.faults, "; ")
	return r.finish(gate.SetupError, res)
}

// bypass runs the real program untouched for the owner's own terminal when
// BLUESLIP_BYPASS=1, with a best-effort log line. The bool is false when bypass
// doesn't apply (not set, or not the owner's terminal).
func bypass(env *Env, op, path string, args []string) (int, bool) {
	if env.Getenv(bypassVar) != "1" {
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
func passThrough(env *Env, path string, args []string) int {
	res, err := runner.Run(context.Background(), path, args, childEnv(env), env.Stdio, 0, nil)
	if err != nil {
		sayf(env.Stderr,
			"blueslip: setup problem: can't run %s: %v. Run 'blueslip doctor'. Don't call ssh directly; tell the owner.\n",
			path, err)
		return exitSetup
	}
	return res.Exit
}
