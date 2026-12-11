package wrap

import (
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/gate"
	"github.com/DanielHreben/blueslip/internal/runner"
)

func argAfter(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

// Sign is git's gpg.ssh.program: it gates `-Y sign` with a key held by a
// configured agent and passes everything else straight to ssh-keygen.
func Sign(env Env, args []string) int {
	if err := guard(env); err != nil {
		return faultExit(env, err)
	}
	real, err := realBinary(env, env.Cfg.RealSSHKeygen, "ssh-keygen")
	if err != nil {
		return faultExit(env, err)
	}
	if y, _ := argAfter(args, "-Y"); y != "sign" {
		return passThrough(env, real, args)
	}
	if code, ok := bypass(env, "sign", real, args); ok {
		return code
	}
	r := newRequest(env, "sign")
	if c := gitCommand(r.anc); c != "" {
		r.setCommand(c)
	} else {
		r.setCommand("ssh-keygen " + strings.Join(args, " "))
	}
	r.folder = gitTop(env.Wd)
	r.target = r.folder
	// ssh-keygen loads the public key from -f or -f.pub and asks the agent
	// first whenever it holds that key, even if a private key file is there
	// too. So any -f signs through the agent when SSH_AUTH_SOCK is ours.
	keyFile, _ := argAfter(args, "-f")
	name, fp, ok := keyFromPub(keyFile)
	if !ok {
		name, fp, ok = keyFromPub(keyFile + ".pub")
	}
	if !ok {
		name = strings.TrimSuffix(filepath.Base(keyFile), ".pub")
	}
	r.key, r.fp = name, fp
	r.facts.Gated = keyFile != "" && env.Backend.Owns(env.Getenv("SSH_AUTH_SOCK"))
	if r.facts.Gated {
		r.matchReason(r.target)
	}
	d := r.decide()
	if !d.Run {
		return r.finish(d.Outcome, runner.Result{})
	}
	if d.Notice {
		r.notice()
	}
	res, err := r.run(real, args, d, nil)
	if err != nil {
		r.fault("can't run %s: %v", real, err)
		r.facts.SetupFault = strings.Join(r.faults, "; ")
		return r.finish(gate.SetupError, res)
	}
	return r.finish(r.afterRun(d, res, false), res)
}
