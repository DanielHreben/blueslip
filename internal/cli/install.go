package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/integration"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/setup"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// The names install links in ~/.local/bin. blueslip itself too: agents run
// `blueslip lodge "<why>"`; scp and sftp start ssh by full path, so they get
// links of their own.
const (
	linkSSH  = "ssh"
	linkSign = "blueslip-sign"
	linkSelf = "blueslip"
	linkSCP  = "scp"
	linkSFTP = "sftp"

	keySignProgram = "gpg.ssh.program"
	keySSHCommand  = "core.sshCommand"
)

func linkNames() []string { return []string{linkSSH, linkSign, linkSelf, linkSCP, linkSFTP} }

// gitSettings are the git settings install makes, each with the link it points at.
func gitSettings() [][2]string {
	return [][2]string{{keySignProgram, linkSign}, {keySSHCommand, linkSSH}}
}

// notifyOptions tells notifiers about this install, from the env's HOME.
func notifyOptions(env *wrap.Env) notify.Options {
	return notify.Options{
		Home: homeOf(env), Self: env.Self, Blueslip: filepath.Join(binDir(env), linkSelf), Version: env.Version,
	}
}

// linkTarget is what install's links point at: the path the owner ran
// blueslip by, such as Homebrew's, which survives upgrades (decision 0042),
// unless that's one of install's own links; else the binary's real path.
func linkTarget(env *wrap.Env) string {
	t := env.Invoked
	if t == "" || filepath.Dir(t) == binDir(env) {
		if dest, err := os.Readlink(filepath.Join(binDir(env), linkSelf)); err == nil && sameFile(dest, env.Self) {
			return dest
		}
		return env.Self
	}
	return t
}

// isBlueslipLink reports whether the link at p leads to a blueslip: this one,
// or one an upgrade has since removed.
func isBlueslipLink(env *wrap.Env, p string) (string, bool) {
	dest, err := os.Readlink(p)
	if err != nil {
		return "", false
	}
	return dest, sameFile(dest, env.Self) || filepath.Base(dest) == linkSelf
}

// installer makes changes, recording each one for uninstall.
type installer struct {
	env  *wrap.Env
	in   *bufio.Scanner
	out  io.Writer
	yes  bool
	recs []setup.Record
}

// ask puts a question to the owner, unless --yes answered it.
func (i *installer) ask(question string) bool {
	if i.yes {
		return true
	}
	outf(i.out, "%s [y/N] ", question)
	i.in.Scan()
	a := strings.TrimSpace(strings.ToLower(i.in.Text()))
	return a == "y" || a == "yes"
}

// apply makes the changes in order, recording each; false (with the reason
// printed) when one fails.
func (i *installer) apply(changes []setup.Change) bool {
	for _, c := range changes {
		r, err := c.Apply()
		if err != nil {
			outln(i.out, "blueslip:", err)
			return false
		}
		i.recs = setup.Add(i.recs, r)
		if err := setup.SaveRecords(i.env.Paths.Install, i.recs); err != nil {
			outln(i.out, "blueslip: warning:", err)
		}
	}
	return true
}

func list(out io.Writer, heading string, changes []setup.Change) {
	outln(out, heading)
	for _, c := range changes {
		outln(out, "  "+c.Describe)
	}
}

// linkChanges are the links still to make; an error names one in the way.
func linkChanges(env *wrap.Env) ([]setup.Change, error) {
	bin, target := binDir(env), linkTarget(env)
	var changes []setup.Change
	for _, name := range linkNames() {
		l := filepath.Join(bin, name)
		dest, ours := isBlueslipLink(env, l)
		if dest == target {
			continue
		}
		describe := "link " + l + " → " + target
		if ours {
			describe += " (was → " + dest + ")"
		} else if _, err := os.Lstat(l); err == nil {
			return nil, fmt.Errorf("%s exists and isn't a link to blueslip; move it away and run install again", l)
		}
		changes = append(changes, setup.Change{Describe: describe, Apply: func() (setup.Record, error) {
			if ours {
				if err := os.Remove(l); err != nil {
					return setup.Record{}, fmt.Errorf("can't replace %s: %w", l, err)
				}
			}
			if err := mkdirShared(bin); err != nil {
				return setup.Record{}, err
			}
			if err := os.Symlink(target, l); err != nil {
				return setup.Record{}, fmt.Errorf("can't link %s: %w", l, err)
			}
			return setup.Record{Kind: setup.KindLink, Target: l, Value: target}, nil
		}})
	}
	return changes, nil
}

// gitChanges are the git settings still to make, through `git config --global` (decision 0037).
func gitChanges(env *wrap.Env) []setup.Change {
	var changes []setup.Change
	for _, s := range gitSettings() {
		key, want := s[0], filepath.Join(binDir(env), s[1])
		cur, set := gitLookup(env, key)
		if set && cur == want {
			continue
		}
		var prev *string
		if set {
			prev = &cur
		}
		changes = append(changes, setup.Change{
			Describe: fmt.Sprintf("git config --global %s %s (was %q)", key, want, cur),
			Apply: func() (setup.Record, error) {
				if _, err := gitGlobal(env, key, want); err != nil {
					return setup.Record{}, fmt.Errorf("git config %s: %w", key, err)
				}
				return setup.Record{Kind: setup.KindGit, Target: key, Value: want, Previous: prev}, nil
			},
		})
	}
	return changes
}

// gitLookup is the global git setting key, and whether it's set.
func gitLookup(env *wrap.Env, key string) (string, bool) {
	v, err := gitGlobal(env, "--get", key)
	return v, err == nil
}

// Install makes the links in ~/.local/bin, points git at them and sets up
// the notifier, behind one question (decision 0034); then offers each agent's
// hook with its own (0035). It ends by running doctor.
func Install(env *wrap.Env, args []string, in io.Reader, out io.Writer) int {
	i := &installer{env: env, in: bufio.NewScanner(in), out: out, yes: len(args) > 0 && args[0] == flagYesArg}
	recs, err := setup.LoadRecords(env.Paths.Install)
	if err != nil {
		outln(out, "blueslip: warning:", err)
	}
	i.recs = recs
	core, err := linkChanges(env)
	if err != nil {
		outln(out, "blueslip:", err)
		return exitFailed
	}
	notifier, err := env.Notifier.Setup()
	if err != nil {
		outf(out, "blueslip: notifier %s: %v\n", env.Notifier.Name(), err)
		return exitFailed
	}
	core = append(append(core, gitChanges(env)...), notifier...)
	if len(core) > 0 {
		list(out, "blueslip install will:", core)
		if !i.ask("Apply these changes?") {
			outln(out, "nothing changed")
			return exitFailed
		}
		if !i.apply(core) {
			return exitFailed
		}
	}
	i.offerHooks()
	outln(out)
	return Doctor(env, out)
}

// offerHooks asks about each found agent's hook on its own.
func (i *installer) offerHooks() {
	for _, agent := range integration.All(integrationOptions(i.env)) {
		if !agent.Found() {
			continue
		}
		changes, err := agent.Install()
		if err != nil {
			outf(i.out, "blueslip: %s's hook: %v\n", agent.Name(), err)
			continue
		}
		if len(changes) == 0 {
			continue
		}
		list(i.out, "blueslip install can also:", changes)
		if !i.ask("Add this hook?") {
			outln(i.out, "hook skipped")
			continue
		}
		i.apply(changes)
	}
}
