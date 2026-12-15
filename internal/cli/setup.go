package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/setup"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

const (
	probeTimeout = 2 * time.Second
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
	cmd.Env = append(os.Environ(), "HOME="+homeOf(env))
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
	cs = append(cs, checkStore(env)...)
	cs = append(cs, env.Notifier.Checks()...)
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
	cs := make([]setup.Check, 0, len(env.Backends))
	for _, b := range env.Backends {
		ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
		keys, err := b.Health(ctx)
		cancel()
		if err != nil {
			cs = append(cs, setup.Check{
				Name:   "key agent",
				Detail: fmt.Sprintf("%s: %v", b.Name(), err),
				Fix:    "start the key agent and unlock it, or fix its socket in the config's [[key_agent]]",
			})
			continue
		}
		cs = append(cs, setup.Check{
			Name: "key agent", OK: true,
			Detail: fmt.Sprintf("%s at %s answers, %d keys (%s)", b.Name(), b.Socket(), len(keys), strings.Join(keys, ", ")),
		})
	}
	return cs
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
	f, err := os.Open(path) //nolint:gosec // G304: reads the owner's own ssh config, which is the point
	if err != nil {
		return nil
	}
	defer func() {
		if err := f.Close(); err != nil {
			return // read-only: a failed close loses nothing
		}
	}()
	var hosts []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) > 1 && strings.EqualFold(fields[0], "host") {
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

// installPlan is what `blueslip install` means to change.
type installPlan struct {
	env      *wrap.Env
	bin      string
	links    []string
	settings [][2]string    // git config key and the value to give it
	notifier []setup.Change // what the notifier needs set up
	todo     []string       // each change, worded for the owner
}

func (p *installPlan) linked(l string) bool {
	target, err := os.Readlink(l)
	return err == nil && sameFile(target, p.env.Self)
}

// planLinks adds the links still to make; ok is false (with the reason printed) when one is in the way.
func (p *installPlan) planLinks(out io.Writer) bool {
	for _, l := range p.links {
		if p.linked(l) {
			continue
		}
		if _, err := os.Lstat(l); err == nil {
			outf(out, "blueslip: %s exists and isn't a link to blueslip; move it away and run install again\n", l)
			return false
		}
		p.todo = append(p.todo, "link "+l+" → "+p.env.Self)
	}
	return true
}

// planNotifier adds what the notifier needs set up; ok is false (with the reason printed) when it can't be.
func (p *installPlan) planNotifier(out io.Writer) bool {
	changes, err := p.env.Notifier.Setup()
	if err != nil {
		outf(out, "blueslip: notifier %s: %v\n", p.env.Notifier.Name(), err)
		return false
	}
	p.notifier = changes
	for _, c := range changes {
		p.todo = append(p.todo, c.Describe)
	}
	return true
}

func (p *installPlan) planSettings() {
	for _, s := range p.settings {
		if cur := gitSetting(p.env, s[0]); cur != s[1] {
			p.todo = append(p.todo, fmt.Sprintf("git config --global %s %s (was %q)", s[0], s[1], cur))
		}
	}
}

// list shows the owner each change.
func (p *installPlan) list(out io.Writer) {
	outln(out, "blueslip install will:")
	for _, t := range p.todo {
		outln(out, "  "+t)
	}
}

// askOwner puts the question to the owner and reports whether they said yes.
func askOwner(in io.Reader, out io.Writer) bool {
	outf(out, "Apply these changes? [y/N] ")
	sc := bufio.NewScanner(in)
	sc.Scan()
	if a := strings.TrimSpace(strings.ToLower(sc.Text())); a != "y" && a != "yes" {
		outln(out, "nothing changed")
		return false
	}
	return true
}

// apply makes the changes; false (with the reason printed) when one fails.
func (p *installPlan) apply(out io.Writer) bool {
	if err := mkdirShared(p.bin); err != nil {
		outln(out, "blueslip:", err)
		return false
	}
	for _, l := range p.links {
		if p.linked(l) {
			continue
		}
		if err := os.Symlink(p.env.Self, l); err != nil {
			outln(out, "blueslip:", err)
			return false
		}
	}
	for _, s := range p.settings {
		if _, err := gitGlobal(p.env, s[0], s[1]); err != nil {
			outf(out, "blueslip: git config %s: %v\n", s[0], err)
			return false
		}
	}
	for _, c := range p.notifier {
		if _, err := c.Apply(); err != nil {
			outln(out, "blueslip:", err)
			return false
		}
	}
	return true
}

// Install links ssh, blueslip-sign, scp and sftp in ~/.local/bin and points git at them.
func Install(env *wrap.Env, args []string, in io.Reader, out io.Writer) int {
	yes := len(args) > 0 && args[0] == "--yes"
	bin := binDir(env)
	// blueslip itself too: agents run `blueslip lodge "<why>"`; scp and sftp start ssh
	// by full path, so they get links of their own.
	sign, ssh := filepath.Join(bin, "blueslip-sign"), filepath.Join(bin, "ssh")
	p := &installPlan{
		env: env, bin: bin,
		links: []string{
			ssh, sign, filepath.Join(bin, "blueslip"), filepath.Join(bin, "scp"), filepath.Join(bin, "sftp"),
		},
		settings: [][2]string{{"gpg.ssh.program", sign}, {"core.sshCommand", ssh}},
	}
	if !p.planLinks(out) || !p.planNotifier(out) {
		return exitFailed
	}
	p.planSettings()
	if len(p.todo) > 0 {
		p.list(out)
		if !yes && !askOwner(in, out) || !p.apply(out) {
			return exitFailed
		}
	}
	outln(out)
	return Doctor(env, out)
}
