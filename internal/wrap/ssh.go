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

// scanArgs finds the destination and whether ssh is asked for something
// other than a connection (-V, -G, -Q, -O). ssh reads options before the
// destination and after it, up to the first argument that isn't an option
// (the remote command) or "--".
func scanArgs(args []string) (dest string, special bool) {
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
		for j := 1; j < len(a); j++ {
			c := a[j]
			if c == 'V' || c == 'G' || c == 'Q' || c == 'O' {
				special = true
			}
			if strings.IndexByte(valueFlags, c) >= 0 {
				if j == len(a)-1 {
					i++ // the value is the next arg
				}
				break
			}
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

// resolve runs the real `ssh -G` and returns its settings (first value wins).
func resolve(env Env, real string, args []string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, real, append([]string{"-G"}, args...)...)
	cmd.Env = childEnv(env)
	cmd.WaitDelay = 500 * time.Millisecond // a leftover child may hold the pipe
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

// controlCheck says whether a shared connection answers. A socket that
// doesn't answer (or whose master is gone) is removed if it's ours.
func controlCheck(env Env, real, path string, args []string) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, real, append([]string{"-O", "check"}, args...)...)
	cmd.Env = childEnv(env)
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if cmd.Run() == nil {
		return true
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == os.Getuid() {
		os.Remove(path)
	}
	return false
}

// Mark records that a connection authenticated (called via LocalCommand).
func Mark(paths config.Paths, id string) error {
	if id == "" || strings.ContainsAny(id, "/.") {
		return fmt.Errorf("bad mark id %q", id)
	}
	f, err := os.OpenFile(filepath.Join(paths.Marks, id), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// SSH is the ssh wrapper.
func SSH(env Env, args []string) int {
	if err := guard(env); err != nil {
		return faultExit(env, err)
	}
	real, err := realBinary(env, env.Cfg.RealSSH, "ssh")
	if err != nil {
		return faultExit(env, err)
	}
	if code, ok := bypass(env, "ssh", real, args); ok {
		return code
	}
	dest, special := scanArgs(args)
	if special || dest == "" {
		return passThrough(env, real, args)
	}
	r := newRequest(env, "ssh")
	r.setCommand("ssh " + strings.Join(args, " "))
	r.folder = canon(env.Wd)
	alias := dest
	if i := strings.LastIndexByte(alias, '@'); i >= 0 {
		alias = alias[i+1:]
	}
	r.target = alias
	conf, err := resolve(env, real, args)
	if err != nil {
		r.fault("%v", err)
	} else {
		r.target = conf["hostname"]
		agentSock := conf["identityagent"]
		if agentSock == "" || agentSock == "SSH_AUTH_SOCK" {
			agentSock = env.Getenv("SSH_AUTH_SOCK")
		}
		r.facts.Gated = agentSock != "none" && env.Backend.Owns(expandHome(agentSock))
		if idf := expandHome(conf["identityfile"]); idf != "" {
			if !strings.HasSuffix(idf, ".pub") {
				idf += ".pub"
			}
			r.key, r.fp, _ = keyFromPub(idf)
		}
		if cp := conf["controlpath"]; r.facts.Gated && cp != "" && cp != "none" {
			r.facts.Reused = controlCheck(env, real, expandHome(cp), args)
		}
	}
	if d := r.decide(); d.Outcome == gate.Reused {
		// Over the shared connection. If its master refuses the session, ssh
		// would log in afresh with the agent, past the gate; these options make
		// that fail instead, and the request goes through the gate.
		res, err := r.run(real, append(append([]string(nil), reuseOnly...), args...), d, nil)
		if err != nil {
			r.fault("can't run %s: %v", real, err)
			r.facts.SetupFault = strings.Join(r.faults, "; ")
			return r.finish(gate.SetupError, res)
		}
		// Only a refused session request means nothing ran; a master that
		// fails mid-session ("read from master failed") may have run it.
		refused := res.Exit == 255 && res.Interrupted == nil && !res.TimedOut &&
			strings.Contains(res.StderrTail, "mux_client_request_session: session request failed")
		if !refused {
			return r.finish(r.afterRun(d, res, false), res)
		}
		fmt.Fprintln(r.env.Stderr, "blueslip: the shared connection refused the session; it needs a new login")
		r.facts.Reused = false
		args = append([]string{"-o", "ControlPath=none"}, args...)
	}
	return r.gated(real, args, alias)
}

// reuseOnly keeps a session on the shared connection: no agent, keys,
// passwords, jump host or new master for ssh's silent fallback to a fresh login.
var reuseOnly = []string{
	"-o", "ControlMaster=no", "-o", "IdentityAgent=none", "-o", "PubkeyAuthentication=no",
	"-o", "PasswordAuthentication=no", "-o", "KbdInteractiveAuthentication=no",
	"-o", "ProxyJump=none", "-o", "ProxyCommand=none", // a jump host's ssh wouldn't get these options
}

// gated decides and runs a request that isn't carried by a shared connection.
func (r *request) gated(real string, args []string, alias string) int {
	env := r.env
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
	var approved chan struct{}
	markID := ""
	if r.facts.Gated {
		id := newID()
		markID = id
		mark := filepath.Join(env.Paths.Marks, id)
		defer os.Remove(mark)
		runArgs = append([]string{"-o", "PermitLocalCommand=yes", "-o", "LocalCommand=" + shellQuote(env.Self) + " mark " + id}, args...)
		approved = make(chan struct{})
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			t := time.NewTicker(50 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					if _, err := os.Stat(mark); err == nil {
						close(approved)
						return
					}
				}
			}
		}()
	}
	res, err := r.run(real, runArgs, d, approved)
	if err != nil {
		r.fault("can't run %s: %v", real, err)
		r.facts.SetupFault = strings.Join(r.faults, "; ")
		return r.finish(gate.SetupError, res)
	}
	authed := res.Approved && approved != nil
	if approved != nil && !authed && !res.TimedOut {
		// a fast program can exit before the poll sees its mark
		if _, err := os.Stat(filepath.Join(env.Paths.Marks, markID)); err == nil {
			authed = true
		}
	}
	return r.finish(r.afterRun(d, res, authed), res)
}
