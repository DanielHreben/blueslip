package wrap

import (
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/runner"
)

// argAfter is the argument following flag, or "".
func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

// signingKey names the key given by ssh-keygen's -f, as -f or -f.pub; when nothing
// can name it, it's the file name.
func signingKey(agent backend.Backend, keyFile string) backend.Key {
	if key, ok := nameKey(agent, []string{keyFile, keyFile + ".pub"}); ok {
		return key
	}
	return backend.Key{Name: strings.TrimSuffix(filepath.Base(keyFile), ".pub")}
}

// describeSigning fills in what the signing request is about: the command,
// the repo and the key.
func (r *request) describeSigning(args []string) {
	if c := gitCommand(r.anc); c != "" {
		r.setCommand(c)
	} else {
		r.setCommand("ssh-keygen " + strings.Join(args, " "))
	}
	r.folder = gitTop(r.env.Wd)
	r.target = r.folder
	// ssh-keygen loads the public key from -f or -f.pub and asks the agent
	// first whenever it holds that key, even if a private key file is there
	// too. So any -f signs through the agent when SSH_AUTH_SOCK is ours.
	keyFile := argAfter(args, "-f")
	if keyFile != "" {
		r.agent = r.env.guardedAgent(r.env.Getenv("SSH_AUTH_SOCK"))
	}
	key := signingKey(r.agent, keyFile)
	r.key, r.fp = key.Name, key.Fingerprint
	r.facts.Gated = r.agent != nil
	if r.facts.Gated {
		r.matchReason(r.target)
	}
}

// Sign is git's gpg.ssh.program: it gates `-Y sign` with a key held by a
// configured agent and passes everything else straight to ssh-keygen.
func Sign(env *Env, args []string) int {
	if err := guard(env); err != nil {
		return faultExit(env, err)
	}
	realPath, err := realBinary(env, env.Cfg.RealSSHKeygen, "ssh-keygen")
	if err != nil {
		return faultExit(env, err)
	}
	if argAfter(args, "-Y") != "sign" {
		return passThrough(env, realPath, args)
	}
	if code, ok := bypass(env, "sign", realPath, args); ok {
		return code
	}
	r := newRequest(env, "sign")
	r.describeSigning(args)
	d := r.decide()
	if !d.Run {
		return r.finish(d.Outcome, runner.Result{})
	}
	if d.Notice {
		r.notice()
	}
	res, err := r.run(realPath, args, d, nil)
	if err != nil {
		return r.setupFailed(realPath, err, res)
	}
	return r.finish(r.afterRun(d, res, false), res)
}
