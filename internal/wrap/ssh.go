package wrap

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/gate"
	"github.com/DanielHreben/blueslip/internal/runner"
)

// ssh options that take a value (ssh(1) synopsis).
const valueFlags = "BbcDEeFIiJLlmOoPpQRSWw"

// cluster is what an option argument such as "-qV" holds.
type cluster struct {
	special   bool // it holds -V, -G, -Q or -O
	valueNext bool // its last option takes the next argument as its value
}

// scanCluster reads one option argument. An option that takes a value ends the cluster.
func scanCluster(a string) cluster {
	var cl cluster
	for j := 1; j < len(a); j++ {
		c := a[j]
		if c == 'V' || c == 'G' || c == 'Q' || c == 'O' {
			cl.special = true
		}
		if strings.IndexByte(valueFlags, c) >= 0 {
			cl.valueNext = j == len(a)-1
			return cl
		}
	}
	return cl
}

// scanArgs finds the destination and whether ssh is asked for something
// other than a connection (-V, -G, -Q, -O). ssh reads options before the
// destination and after it, up to the first argument that isn't an option
// (the remote command) or "--".
func scanArgs(args []string) (string, bool) {
	dest, special := "", false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if dest == "" && i+1 < len(args) {
				dest = args[i+1]
			}
			return dest, special
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if dest != "" {
				return dest, special // the remote command starts here
			}
			dest = a
			continue
		}
		cl := scanCluster(a)
		special = special || cl.special
		if cl.valueNext {
			i++ // the value is the next arg
		}
	}
	return dest, special
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

const (
	// resolveTimeout bounds `ssh -G`.
	resolveTimeout = 5 * time.Second
	// controlCheckTimeout bounds `ssh -O check`.
	controlCheckTimeout = 3 * time.Second
	// markPollInterval is how often a gated login is checked for its mark.
	markPollInterval = 50 * time.Millisecond
	// sshFailExit is the exit code ssh itself uses for a failed connection or session.
	sshFailExit = 255
	// markFilePerm is the mode of a mark file.
	markFilePerm os.FileMode = 0o600
)

// resolve runs the real `ssh -G` and returns its settings (first value wins).
func resolve(env *Env, realPath string, args []string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	defer cancel()
	//nolint:gosec // G204: running the real ssh with the caller's arguments is this tool's purpose
	cmd := exec.CommandContext(ctx, realPath, append([]string{"-G"}, args...)...)
	cmd.Env = childEnv(env)
	cmd.WaitDelay = waitDelay // a leftover child may hold the pipe
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ssh -G failed: %w %s", err, strings.TrimSpace(errb.String()))
	}
	conf := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			continue
		}
		if _, seen := conf[k]; !seen {
			conf[k] = v
		}
	}
	return conf, nil
}

// removeQuietly deletes a file on a best-effort basis: a leftover is harmless.
func removeQuietly(path string) {
	_ = os.Remove(path) //nolint:errcheck // a socket that's already gone is what we wanted
}

// controlCheck says whether a shared connection answers. A socket that
// doesn't answer (or whose master is gone) is removed if it's ours.
func controlCheck(env *Env, realPath, path string, args []string) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), controlCheckTimeout)
	defer cancel()
	//nolint:gosec // G204: running the real ssh with the caller's arguments is this tool's purpose
	cmd := exec.CommandContext(ctx, realPath, append([]string{"-O", "check"}, args...)...)
	cmd.Env = childEnv(env)
	cmd.WaitDelay = waitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if cmd.Run() == nil {
		return true
	}
	if ownedBySelf(fi) {
		removeQuietly(path)
	}
	return false
}

// ownedBySelf says whether this user owns the file.
func ownedBySelf(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// Mark records that a connection authenticated (called via LocalCommand).
func Mark(paths *config.Paths, id string) error {
	if id == "" || strings.ContainsAny(id, "/.") {
		return fmt.Errorf("bad mark id %q", id)
	}
	// The id holds no separator or dot, so the file stays inside the marks folder.
	//nolint:gosec // G304: see above
	f, err := os.OpenFile(filepath.Join(paths.Marks, id), os.O_CREATE|os.O_WRONLY, markFilePerm)
	if err != nil {
		return err //nolint:wrapcheck // the *PathError already names the file, and the message is the owner's to read
	}
	return f.Close() //nolint:wrapcheck // as above: the *PathError names the file
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// aliasOf is the host part of an ssh destination ("user@host" gives "host").
func aliasOf(dest string) string {
	if _, host, ok := strings.CutLast(dest, "@"); ok {
		return host
	}
	return dest
}

// agentSocket is the agent socket ssh will use, given its resolved settings.
func agentSocket(env *Env, conf map[string]string) string {
	agentSock := conf["identityagent"]
	if agentSock == "" || agentSock == "SSH_AUTH_SOCK" {
		agentSock = env.Getenv("SSH_AUTH_SOCK")
	}
	return agentSock
}

// resolveFacts asks the real ssh how it would connect, and fills in the
// target, the key and whether the agent is ours and a shared connection is up.
func (r *request) resolveFacts(realPath string, args []string) {
	conf, err := resolve(&r.env, realPath, args)
	if err != nil {
		r.faultf("%v", err)
		return
	}
	r.target = conf["hostname"]
	agentSock := agentSocket(&r.env, conf)
	if agentSock != noneValue {
		r.agent = r.env.guardedAgent(expandHome(agentSock))
	}
	r.facts.Gated = r.agent != nil
	if idf := expandHome(conf["identityfile"]); idf != "" {
		if !strings.HasSuffix(idf, ".pub") {
			idf += ".pub"
		}
		key, _ := nameKey(r.agent, []string{idf}) // ssh has no name when nothing can name the key
		r.key, r.fp = key.Name, key.Fingerprint
	}
	if cp := conf["controlpath"]; r.facts.Gated && cp != "" && cp != noneValue {
		r.facts.Reused = controlCheck(&r.env, realPath, expandHome(cp), args)
	}
}

// SSH is the ssh wrapper.
func SSH(env *Env, args []string) int {
	if err := guard(env); err != nil {
		return faultExit(env, err)
	}
	realPath, err := realBinary(env, env.Cfg.RealSSH, "ssh")
	if err != nil {
		return faultExit(env, err)
	}
	if code, ok := bypass(env, "ssh", realPath, args); ok {
		return code
	}
	dest, special := scanArgs(args)
	if special || dest == "" {
		return passThrough(env, realPath, args)
	}
	r := newRequest(env, "ssh")
	r.setCommand("ssh " + strings.Join(args, " "))
	r.folder = canon(env.Wd)
	alias := aliasOf(dest)
	r.target = alias
	r.resolveFacts(realPath, args)
	if d := r.decide(); d.Outcome == gate.Reused {
		code, refused := r.overSharedConnection(realPath, args, d)
		if !refused {
			return code
		}
		args = append([]string{"-o", "ControlPath=none"}, args...)
	}
	return r.gated(realPath, args, alias)
}

// overSharedConnection runs a session over the shared connection. If its
// master refuses the session, ssh would log in afresh with the agent, past the
// gate; the reuse-only options make that fail instead, and refused says the
// request must go through the gate (the code is then meaningless). The results are
// the exit code and refused.
func (r *request) overSharedConnection(realPath string, args []string, d gate.Decision) (int, bool) {
	res, err := r.run(realPath, append(reuseOnlyArgs(), args...), d, nil)
	if err != nil {
		return r.setupFailed(realPath, err, res), false
	}
	// Only a refused session request means nothing ran; a master that
	// fails mid-session ("read from master failed") may have run it.
	refused := res.Exit == sshFailExit && res.Interrupted == nil && !res.TimedOut &&
		strings.Contains(res.StderrTail, "mux_client_request_session: session request failed")
	if !refused {
		return r.finish(r.afterRun(d, res, false), res), false
	}
	sayf(r.env.Stderr, "blueslip: the shared connection refused the session; it needs a new login\n")
	r.facts.Reused = false
	return 0, true
}

// reuseOnlyArgs keeps a session on the shared connection: no agent, keys,
// passwords, jump host or new master for ssh's silent fallback to a fresh login.
func reuseOnlyArgs() []string {
	return []string{
		"-o", "ControlMaster=no", "-o", "IdentityAgent=none", "-o", "PubkeyAuthentication=no",
		"-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no",
		"-o", "ProxyJump=none", "-o", "ProxyCommand=none", // a jump host's ssh wouldn't get these options
	}
}

// watchMark polls for the mark file a successful login creates. Its found
// channel is closed when the file appears; stop ends the polling.
func watchMark(mark string) *markWatch {
	w := &markWatch{found: make(chan struct{}), done: make(chan struct{})}
	go func() {
		t := time.NewTicker(markPollInterval)
		defer t.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-t.C:
				if fileExists(mark) {
					close(w.found)
					return
				}
			}
		}
	}()
	return w
}

// markWatch is a running poll for a mark file.
type markWatch struct {
	found chan struct{} // closed when the mark appears
	done  chan struct{} // closed to end the polling
}

func (w *markWatch) stop() { close(w.done) }

// authenticated says whether the login got far enough to leave its mark.
func authenticated(res runner.Result, mark string) bool {
	if res.Approved {
		return true
	}
	// a fast program can exit before the poll sees its mark
	return !res.TimedOut && fileExists(mark)
}

// gated decides and runs a request that isn't carried by a shared connection.
func (r *request) gated(realPath string, args []string, alias string) int {
	if r.facts.Gated {
		r.matchReason(r.target, alias)
	}
	d := r.decide()
	if !d.Run {
		return r.finish(d.Outcome, runner.Result{})
	}
	if d.Notice {
		r.notice()
	}
	runArgs := args
	var approved <-chan struct{}
	mark := ""
	if r.facts.Gated {
		id := newID()
		mark = filepath.Join(r.env.Paths.Marks, id)
		defer removeQuietly(mark)
		runArgs = append([]string{
			"-o", "PermitLocalCommand=yes", "-o", "LocalCommand=" + shellQuote(r.env.Self) + " mark " + id,
		}, args...)
		w := watchMark(mark)
		approved = w.found
		defer w.stop()
	}
	res, err := r.run(realPath, runArgs, d, approved)
	if err != nil {
		return r.setupFailed(realPath, err, res)
	}
	return r.finish(r.afterRun(d, res, approved != nil && authenticated(res, mark)), res)
}
