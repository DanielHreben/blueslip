package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/appbundle"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

func homeOf(env wrap.Env) string {
	if h := env.Getenv("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

func binDir(env wrap.Env) string { return filepath.Join(homeOf(env), ".local", "bin") }

// AppPath is where BlueSlip.app (the notifier) lives.
func AppPath(env wrap.Env) string { return filepath.Join(homeOf(env), "Applications", "BlueSlip.app") }

// newAppNotifier builds the notifier for a freshly installed app; tests replace it.
var newAppNotifier = func(app, log string) notify.Notifier { return notify.NewApp(app, log) }

// bundleBuilder builds BlueSlip.app; tests replace Run.
var bundleBuilder = appbundle.Builder{Run: func(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}}

// gitGlobal runs `git config --global …` against the env's HOME.
func gitGlobal(env wrap.Env, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"config", "--global"}, args...)...)
	cmd.Env = append(os.Environ(), "HOME="+homeOf(env))
	if g := env.Getenv("GIT_CONFIG_GLOBAL"); g != "" {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+g)
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// lookAll returns every executable called name on the env's PATH, in order.
func lookAll(env wrap.Env, name string) []string {
	var out []string
	for _, dir := range filepath.SplitList(env.Getenv("PATH")) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			out = append(out, p)
		}
	}
	return out
}

func realOn(env wrap.Env, configured, name string) (string, error) {
	if configured != "" {
		if _, err := os.Stat(configured); err != nil {
			return "", err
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

// Check is one line of doctor's report.
type Check struct {
	Name     string
	OK       bool
	Detail   string
	Fix      string
	WarnOnly bool
}

func checks(env wrap.Env) []Check {
	var cs []Check
	add := func(c Check) { cs = append(cs, c) }

	if env.CfgErr != nil {
		add(Check{Name: "config", Detail: env.CfgErr.Error(), Fix: "fix " + env.Paths.Config + " (or remove it for the defaults)"})
	} else {
		add(Check{Name: "config", OK: true, Detail: fmt.Sprintf("%s (mode: %s)", env.Paths.Config, env.Cfg.Mode)})
	}

	all := lookAll(env, "ssh")
	switch {
	case len(all) == 0 || !sameFile(all[0], env.Self):
		first := "nothing"
		if len(all) > 0 {
			first = all[0]
		}
		add(Check{Name: "PATH", Detail: "the first ssh on PATH is " + first, Fix: "run 'blueslip install' and put " + binDir(env) + " first on PATH"})
	default:
		add(Check{Name: "PATH", OK: true, Detail: all[0] + " → blueslip, before the real ssh"})
	}

	var copyFaults []string
	for _, name := range []string{"scp", "sftp"} {
		if all := lookAll(env, name); len(all) == 0 || !sameFile(all[0], env.Self) {
			copyFaults = append(copyFaults, name)
		}
	}
	if len(copyFaults) > 0 {
		add(Check{Name: "scp, sftp", Detail: strings.Join(copyFaults, ", ") + " not reached through blueslip (they start ssh by full path)", Fix: "run 'blueslip install' and put " + binDir(env) + " first on PATH"})
	} else {
		add(Check{Name: "scp, sftp", OK: true, Detail: "→ blueslip, which gives them its ssh"})
	}

	prog, _ := gitGlobal(env, "--get", "gpg.ssh.program")
	sshCmd, _ := gitGlobal(env, "--get", "core.sshCommand")
	// The link matters too: argv[0] decides what blueslip does.
	if !sameFile(prog, env.Self) || filepath.Base(prog) != "blueslip-sign" || !sameFile(sshCmd, env.Self) || filepath.Base(sshCmd) != "ssh" {
		add(Check{Name: "git", Detail: fmt.Sprintf("gpg.ssh.program=%q core.sshCommand=%q", prog, sshCmd), Fix: "run 'blueslip install'"})
	} else {
		add(Check{Name: "git", OK: true, Detail: "gpg.ssh.program → blueslip-sign, core.sshCommand → ssh (both blueslip)"})
	}

	rs, err1 := realOn(env, env.Cfg.RealSSH, "ssh")
	rk, err2 := realOn(env, env.Cfg.RealSSHKeygen, "ssh-keygen")
	if err1 != nil || err2 != nil {
		add(Check{Name: "real binaries", Detail: fmt.Sprint(firstErr(err1, err2)), Fix: "install OpenSSH, or set real_ssh / real_ssh_keygen in the config"})
	} else {
		add(Check{Name: "real binaries", OK: true, Detail: rs + ", " + rk})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	keys, err := env.Backend.Health(ctx)
	cancel()
	if err != nil {
		add(Check{Name: "back-end", Detail: fmt.Sprintf("%s: %v", env.Backend.Name(), err), Fix: "start the key agent (unlock Bitwarden, SSH agent on) or fix bitwarden_socket"})
	} else {
		add(Check{Name: "back-end", OK: true, Detail: fmt.Sprintf("%s: socket answers, %d keys (%s)", env.Backend.Name(), len(keys), strings.Join(keys, ", "))})
	}

	if env.Store == nil {
		add(Check{Name: "store, log", Detail: fmt.Sprintf("%v", env.CfgErr), Fix: "make " + env.Paths.Reasons + " and " + filepath.Dir(env.Paths.Log) + " writable (or allow them in your sandbox)"})
	} else {
		add(Check{Name: "store, log", OK: true, Detail: env.Paths.Reasons + ", " + env.Paths.Log})
	}

	if runtime.GOOS == "darwin" && env.Cfg.Notifier == "macos" {
		if _, err := os.Stat(filepath.Join(AppPath(env), "Contents", "MacOS", appbundle.Executable)); err != nil {
			add(Check{Name: "BlueSlip.app", Detail: AppPath(env) + " is missing (notices fall back to Script Editor's)", Fix: "run 'blueslip install'"})
		} else {
			add(Check{Name: "BlueSlip.app", OK: true, Detail: AppPath(env)})
		}
	}

	if err := env.Notifier.Test(); err != nil {
		fix := "allow notifications for Script Editor / osascript in System Settings"
		if _, isApp := env.Notifier.(*notify.App); isApp {
			fix = "System Settings → Notifications → Blue Slip: Allow notifications, style Alerts"
		}
		add(Check{Name: "notices", Detail: err.Error(), Fix: fix})
	} else {
		detail := "test notice posted"
		if _, isApp := env.Notifier.(*notify.App); isApp {
			detail = "notifications allowed"
		}
		add(Check{Name: "notices", OK: true, Detail: detail})
	}

	if jumps := jumpHosts(env, rs); len(jumps) > 0 {
		add(Check{Name: "jump hosts", WarnOnly: true, Detail: "ProxyJump on " + strings.Join(jumps, ", "), Fix: "the jump leg isn't wrapped: its prompt follows the final host's notice, or comes with none when that host isn't gated"})
	}
	return cs
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// jumpHosts lists Host entries in ~/.ssh/config that use ProxyJump.
func jumpHosts(env wrap.Env, realSSH string) []string {
	if realSSH == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(homeOf(env), ".ssh", "config"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var hosts, out []string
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
	for _, h := range hosts {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b, err := exec.CommandContext(ctx, realSSH, "-G", h).Output()
		cancel()
		if err == nil && strings.Contains(string(b), "\nproxyjump ") && !strings.Contains(string(b), "\nproxyjump none") {
			out = append(out, h)
		}
	}
	return out
}

// Doctor prints each check; exit 1 if any failed.
func Doctor(env wrap.Env, out io.Writer) int {
	code := 0
	for _, c := range checks(env) {
		switch {
		case c.OK:
			fmt.Fprintf(out, "ok   %-14s %s\n", c.Name, c.Detail)
		case c.WarnOnly:
			fmt.Fprintf(out, "warn %-14s %s → %s\n", c.Name, c.Detail, c.Fix)
		default:
			fmt.Fprintf(out, "FAIL %-14s %s → %s\n", c.Name, c.Detail, c.Fix)
			code = 1
		}
	}
	return code
}

// Install links ssh, blueslip-sign, scp and sftp in ~/.local/bin and points git at them.
func Install(env wrap.Env, args []string, in io.Reader, out io.Writer) int {
	yes := len(args) > 0 && args[0] == "--yes"
	bin := binDir(env)
	// blueslip itself too: agents run `blueslip lodge "<why>"`; scp and sftp start ssh
	// by full path, so they get links of their own.
	links := []string{filepath.Join(bin, "ssh"), filepath.Join(bin, "blueslip-sign"), filepath.Join(bin, "blueslip"), filepath.Join(bin, "scp"), filepath.Join(bin, "sftp")}
	var todo []string
	for _, l := range links {
		if target, err := os.Readlink(l); err == nil && sameFile(target, env.Self) {
			continue
		}
		if _, err := os.Lstat(l); err == nil {
			fmt.Fprintf(out, "blueslip: %s exists and isn't a link to blueslip; move it away and run install again\n", l)
			return 1
		}
		todo = append(todo, "link "+l+" → "+env.Self)
	}
	notifier := filepath.Join(filepath.Dir(env.Self), appbundle.Executable)
	buildApp := runtime.GOOS == "darwin" && env.Cfg.Notifier == "macos"
	if buildApp {
		if _, err := os.Stat(notifier); err != nil {
			fmt.Fprintf(out, "blueslip: no %s next to %s; install it with: go install github.com/DanielHreben/blueslip/cmd/blueslip-notify@latest\n", appbundle.Executable, env.Self)
			return 1
		}
		todo = append(todo, "build "+AppPath(env)+" (notifications; macOS asks once to allow them)")
	}
	settings := [][2]string{{"gpg.ssh.program", links[1]}, {"core.sshCommand", links[0]}}
	for _, s := range settings {
		if cur, _ := gitGlobal(env, "--get", s[0]); cur != s[1] {
			todo = append(todo, fmt.Sprintf("git config --global %s %s (was %q)", s[0], s[1], cur))
		}
	}
	if len(todo) > 0 {
		fmt.Fprintln(out, "blueslip install will:")
		for _, t := range todo {
			fmt.Fprintln(out, "  "+t)
		}
		if !yes {
			fmt.Fprint(out, "Apply these changes? [y/N] ")
			line, _ := bufio.NewReader(in).ReadString('\n')
			if a := strings.TrimSpace(strings.ToLower(line)); a != "y" && a != "yes" {
				fmt.Fprintln(out, "nothing changed")
				return 1
			}
		}
		if err := os.MkdirAll(bin, 0o755); err != nil {
			fmt.Fprintln(out, "blueslip:", err)
			return 1
		}
		for _, l := range links {
			if target, err := os.Readlink(l); err == nil && sameFile(target, env.Self) {
				continue
			}
			if err := os.Symlink(env.Self, l); err != nil {
				fmt.Fprintln(out, "blueslip:", err)
				return 1
			}
		}
		for _, s := range settings {
			if _, err := gitGlobal(env, s[0], s[1]); err != nil {
				fmt.Fprintf(out, "blueslip: git config %s: %v\n", s[0], err)
				return 1
			}
		}
		if buildApp {
			if err := os.MkdirAll(filepath.Dir(AppPath(env)), 0o755); err != nil {
				fmt.Fprintln(out, "blueslip:", err)
				return 1
			}
			if err := bundleBuilder.Build(AppPath(env), notifier, env.Version); err != nil {
				fmt.Fprintln(out, "blueslip: building the app:", err)
				return 1
			}
			env.Notifier = newAppNotifier(AppPath(env), env.Paths.Log) // doctor below checks the new app
		}
	}
	fmt.Fprintln(out)
	return Doctor(env, out)
}
