package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/integration"
	"github.com/DanielHreben/blueslip/internal/setup"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

const (
	probeTimeout        = 2 * time.Second
	checkKeyAgent       = "key agent"
	checkSigningKeyName = "signing key"
	// sharedDirMode is for ~/.local/bin and ~/Applications, which other programs and the Dock must traverse.
	sharedDirMode  = 0o755
	anyExecuteBits = 0o111

	gitConfigVerb = "config"
	fixInstall    = "run 'blueslip install'"
	fixOnPath     = "run 'blueslip install' and put %s first on PATH"
)

func homeOf(env *wrap.Env) string {
	if h := env.Getenv("HOME"); h != "" {
		return h
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func binDir(env *wrap.Env) string { return filepath.Join(homeOf(env), ".local", "bin") }

// mkdirShared makes dir and its parents, readable by everyone like the folders around it.
func mkdirShared(dir string) error {
	//nolint:gosec,wrapcheck // G301: these folders are meant to be traversable by other programs; the PathError names dir
	return os.MkdirAll(dir, sharedDirMode)
}

// gitGlobal runs `git config --global …` against the env's HOME.
func gitGlobal(env *wrap.Env, args ...string) (string, error) {
	// git with the caller's arguments is what this tool exists to run.
	cmd := exec.CommandContext( //nolint:gosec // G204: see above
		context.Background(), "git", append([]string{gitConfigVerb, "--global"}, args...)...)
	// Only the env's own GIT_CONFIG_GLOBAL counts, never this process's.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_CONFIG_GLOBAL=") && !strings.HasPrefix(kv, "HOME=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "HOME="+homeOf(env))
	if g := env.Getenv("GIT_CONFIG_GLOBAL"); g != "" {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+g)
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// gitSetting is the global git setting key, or "" when it isn't set.
func gitSetting(env *wrap.Env, key string) string {
	v, err := gitGlobal(env, "--get", key)
	if err != nil {
		return ""
	}
	return v
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// lookAll returns every executable called name on the env's PATH, in order.
func lookAll(env *wrap.Env, name string) []string {
	var out []string
	for _, dir := range filepath.SplitList(env.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&anyExecuteBits != 0 {
			out = append(out, p)
		}
	}
	return out
}

func realOn(env *wrap.Env, configured, name string) (string, error) {
	if configured != "" {
		if _, err := os.Stat(configured); err != nil {
			return "", err //nolint:wrapcheck // the PathError already names the file; doctor shows it as is
		}
		if sameFile(configured, env.Self) {
			return "", fmt.Errorf("%s is blueslip itself", configured)
		}
		return configured, nil
	}
	for _, p := range lookAll(env, name) {
		if !sameFile(p, env.Self) {
			return p, nil
		}
	}
	return "", fmt.Errorf("no %s on PATH besides blueslip", name)
}

func checks(env *wrap.Env) []setup.Check {
	cs := []setup.Check{
		checkConfig(env),
		checkPath(env),
		checkCopyTools(env),
		checkGit(env),
	}
	realBins := checkRealBinaries(env)
	cs = append(cs, realBins.check)
	cs = append(cs, checkBackends(env)...)
	cs = append(cs, checkSigningKey(env)...)
	cs = append(cs, checkStore(env)...)
	cs = append(cs, env.Notifier.Checks()...)
	for _, agent := range integration.All(integrationOptions(env)) {
		if agent.Found() {
			cs = append(cs, agent.Check())
		}
	}
	if jumps, ok := checkJumpHosts(env, realBins.ssh); ok {
		cs = append(cs, jumps)
	}
	return cs
}

func checkConfig(env *wrap.Env) setup.Check {
	if env.CfgErr != nil {
		return setup.Check{
			Name: "config", Detail: env.CfgErr.Error(),
			Fix: "fix " + env.Paths.Config + " (or remove it for the defaults)",
		}
	}
	return setup.Check{Name: "config", OK: true, Detail: fmt.Sprintf("%s (mode: %s)", env.Paths.Config, env.Cfg.Mode)}
}

func checkPath(env *wrap.Env) setup.Check {
	all := lookAll(env, "ssh")
	if len(all) == 0 || !sameFile(all[0], env.Self) {
		first := "nothing"
		if len(all) > 0 {
			first = all[0]
		}
		return setup.Check{
			Name: "PATH", Detail: "the first ssh on PATH is " + first,
			Fix: fmt.Sprintf(fixOnPath, binDir(env)),
		}
	}
	return setup.Check{Name: "PATH", OK: true, Detail: all[0] + " → blueslip, before the real ssh"}
}

func checkCopyTools(env *wrap.Env) setup.Check {
	var faults []string
	for _, name := range []string{"scp", "sftp"} {
		if all := lookAll(env, name); len(all) == 0 || !sameFile(all[0], env.Self) {
			faults = append(faults, name)
		}
	}
	if len(faults) > 0 {
		return setup.Check{
			Name:   "scp, sftp",
			Detail: strings.Join(faults, ", ") + " not reached through blueslip (they start ssh by full path)",
			Fix:    fmt.Sprintf(fixOnPath, binDir(env)),
		}
	}
	return setup.Check{Name: "scp, sftp", OK: true, Detail: "→ blueslip, which gives them its ssh"}
}

func checkGit(env *wrap.Env) setup.Check {
	prog := gitSetting(env, "gpg.ssh.program")
	sshCmd := gitSetting(env, "core.sshCommand")
	// The link matters too: argv[0] decides what blueslip does.
	if !sameFile(prog, env.Self) || filepath.Base(prog) != "blueslip-sign" ||
		!sameFile(sshCmd, env.Self) || filepath.Base(sshCmd) != "ssh" {
		return setup.Check{
			Name:   "git",
			Detail: fmt.Sprintf("gpg.ssh.program=%q core.sshCommand=%q", prog, sshCmd),
			Fix:    fixInstall,
		}
	}
	return setup.Check{
		Name: "git", OK: true,
		Detail: "gpg.ssh.program → blueslip-sign, core.sshCommand → ssh (both blueslip)",
	}
}

// realBinaries is the "real binaries" check along with the real ssh it found, or "" when there is none.
type realBinaries struct {
	check setup.Check
	ssh   string
}

func checkRealBinaries(env *wrap.Env) realBinaries {
	rs, err1 := realOn(env, env.Cfg.RealSSH, "ssh")
	rk, err2 := realOn(env, env.Cfg.RealSSHKeygen, "ssh-keygen")
	if err1 != nil || err2 != nil {
		return realBinaries{ssh: rs, check: setup.Check{
			Name: "real binaries", Detail: fmt.Sprint(firstErr(err1, err2)),
			Fix: "install OpenSSH, or set real_ssh / real_ssh_keygen in the config",
		}}
	}
	return realBinaries{ssh: rs, check: setup.Check{Name: "real binaries", OK: true, Detail: rs + ", " + rk}}
}

// checkBackends checks that each guarded key agent answers.
func checkBackends(env *wrap.Env) []setup.Check {
	unlisted := env.Cfg.KeyAgents == nil // every supported agent is guarded (decision 0045)
	cs := make([]setup.Check, 0, len(env.Backends)+1)
	answered := false
	for _, b := range env.Backends {
		if _, err := os.Lstat(b.Socket()); unlisted && errors.Is(err, fs.ErrNotExist) {
			cs = append(cs, setup.Check{
				Name: checkKeyAgent, OK: true, Detail: fmt.Sprintf("%s: not found at %s", b.Name(), b.Socket()),
			})
			continue
		}
		c, err := checkBackend(b)
		if unlisted && errors.Is(err, syscall.ECONNREFUSED) { // an agent that quit and left its socket
			c = setup.Check{
				Name: checkKeyAgent, OK: true, Detail: fmt.Sprintf("%s: not running (socket left at %s)", b.Name(), b.Socket()),
			}
		}
		answered = answered || err == nil
		cs = append(cs, c)
	}
	if unlisted && !answered {
		cs = append(cs, setup.Check{
			Name: checkKeyAgent, Detail: "no key agent answers",
			Fix: "start Bitwarden's or Secretive's SSH agent, or list yours in the config's [[key_agent]]",
		})
	}
	return cs
}

// checkBackend checks that one key agent answers, and lists its keys. The error is
// why it didn't answer.
func checkBackend(b backend.Backend) (setup.Check, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	keys, err := b.Health(ctx)
	if err != nil {
		err = fmt.Errorf("%s: %w", b.Name(), err)
		return setup.Check{
			Name:   checkKeyAgent,
			Detail: err.Error(),
			Fix:    "start the key agent and unlock it, or fix its socket in the config's [[key_agent]]",
		}, err
	}
	return setup.Check{
		Name: checkKeyAgent, OK: true,
		Detail: fmt.Sprintf("%s at %s answers, %d keys (%s)", b.Name(), b.Socket(), len(keys), strings.Join(keys, ", ")),
	}, nil
}

// checkSigningKey checks that the public key file git signs with can be read, so a
// signing request names its key. A Secretive key's file lives in its app's container,
// which macOS may keep other apps out of (decision 0044). Only SSH signing with a key
// file is checked.
func checkSigningKey(env *wrap.Env) []setup.Check {
	format, _ := gitGlobal(env, "--get", "gpg.format")   //nolint:errcheck // unset is ""
	key, _ := gitGlobal(env, "--get", "user.signingKey") //nolint:errcheck // unset is ""
	if format != "ssh" || key == "" || strings.HasPrefix(key, "key::") {
		return nil
	}
	if rest, ok := strings.CutPrefix(key, "~/"); ok {
		key = filepath.Join(homeOf(env), rest)
	}
	for _, f := range []string{key, key + ".pub"} {
		if _, ok := backend.FromFile(f); ok {
			return []setup.Check{{Name: checkSigningKeyName, OK: true, Detail: key}}
		}
	}
	return []setup.Check{{
		Name: checkSigningKeyName, WarnOnly: true, Detail: "can't read " + key,
		Fix: "copy the public key into ~/.ssh and point user.signingKey there, " +
			"or let the app that runs git access other apps' data (see the README)",
	}}
}

// checkStore is the store's own checks, or why there's no store.
func checkStore(env *wrap.Env) []setup.Check {
	if env.Store == nil {
		return []setup.Check{{
			Name: "store, log", Detail: fmt.Sprintf("%v", env.CfgErr),
			Fix: "make " + env.Paths.Reasons + " and " + filepath.Dir(env.Paths.Log) +
				" writable (or allow them in your sandbox)",
		}}
	}
	return env.Store.Checks()
}

// checkJumpHosts warns about ProxyJump hosts; ok is false when there are none.
func checkJumpHosts(env *wrap.Env, realSSH string) (setup.Check, bool) {
	jumps := jumpHosts(env, realSSH)
	if len(jumps) == 0 {
		return setup.Check{}, false
	}
	return setup.Check{
		Name: "jump hosts", WarnOnly: true, Detail: "ProxyJump on " + strings.Join(jumps, ", "),
		Fix: "the jump leg isn't wrapped: its prompt follows the final host's notice, " +
			"or comes with none when that host isn't gated",
	}, true
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// sshConfigHosts lists the concrete Host names in ~/.ssh/config (no wildcards or negations).
func sshConfigHosts(env *wrap.Env) []string {
	path := filepath.Join(homeOf(env), ".ssh", "config")
	b, err := os.ReadFile(path) //nolint:gosec // G304: reads the owner's own ssh config, which is the point
	if err != nil {
		return nil
	}
	var hosts []string
	for line := range strings.Lines(string(b)) {
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.EqualFold(fields[0], "host") {
			for _, h := range fields[1:] {
				if !strings.ContainsAny(h, "*?!") {
					hosts = append(hosts, h)
				}
			}
		}
	}
	return hosts
}

// jumpHosts lists Host entries in ~/.ssh/config that use ProxyJump.
func jumpHosts(env *wrap.Env, realSSH string) []string {
	if realSSH == "" {
		return nil
	}
	var out []string
	for _, h := range sshConfigHosts(env) {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		// `ssh -G` with a host name from the owner's config is how jumps are found.
		b, err := exec.CommandContext(ctx, realSSH, "-G", h).Output() //nolint:gosec // G204: see above
		cancel()
		if err == nil && strings.Contains(string(b), "\nproxyjump ") && !strings.Contains(string(b), "\nproxyjump none") {
			out = append(out, h)
		}
	}
	return out
}

// Doctor prints each check; exit 1 if any failed.
func Doctor(env *wrap.Env, out io.Writer) int {
	code := 0
	for _, c := range checks(env) {
		switch {
		case c.OK:
			outf(out, "ok   %-14s %s\n", c.Name, c.Detail)
		case c.WarnOnly:
			outf(out, "warn %-14s %s → %s\n", c.Name, c.Detail, c.Fix)
		default:
			outf(out, "FAIL %-14s %s → %s\n", c.Name, c.Detail, c.Fix)
			code = exitFailed
		}
	}
	return code
}
