package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/DanielHreben/blueslip/internal/appbundle"
	"github.com/DanielHreben/blueslip/internal/integration"
	"github.com/DanielHreben/blueslip/internal/notify"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/setup"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// uninstallPlan is what uninstall will undo, and what it leaves alone and why.
type uninstallPlan struct {
	env     *wrap.Env
	recs    []setup.Record
	changes []setup.Change
	kept    []string
}

// ownerTerminal reports whether the owner is typing in their own terminal (decision 0020).
func ownerTerminal(env *wrap.Env) bool {
	anc, err := env.Proc.Ancestors(env.PPID)
	if err != nil {
		return false
	}
	_, owner := procinfo.Classify(anc, env.Proc.HasTTY(), env.Cfg.AgentApps, env.Cfg.TerminalApps)
	return owner
}

// Uninstall undoes what install did (decision 0036), from the owner's own terminal only.
func Uninstall(env *wrap.Env, args []string, in io.Reader, out io.Writer) int {
	if !ownerTerminal(env) {
		outln(env.Stderr, "blueslip: uninstall runs only from the owner's own terminal: "+
			"ask the owner to run 'blueslip uninstall'")
		return exitFailed
	}
	recs, err := setup.LoadRecords(env.Paths.Install)
	if err != nil {
		outln(out, "blueslip: warning:", err, "(undoing only what clearly belongs to Blue Slip)")
	}
	u := &uninstallPlan{env: env, recs: recs}
	u.planLinks()
	u.planGit()
	u.planHooks(out)
	u.planNotifiers()
	for _, k := range u.kept {
		outln(out, "left alone:", k)
	}
	if len(u.changes) == 0 {
		outln(out, "nothing of Blue Slip's left to undo")
	} else {
		list(out, "blueslip uninstall will:", u.changes)
		i := &installer{env: env, in: bufio.NewScanner(in), out: out, yes: len(args) > 0 && args[0] == flagYesArg}
		if !i.ask("Undo these changes?") {
			outln(out, "nothing changed")
			return exitFailed
		}
		if !u.apply(out) {
			return exitFailed
		}
	}
	u.farewell(out)
	return 0
}

func (u *uninstallPlan) apply(out io.Writer) bool {
	for _, c := range u.changes {
		if _, err := c.Apply(); err != nil {
			outln(out, "blueslip:", err)
			return false
		}
	}
	if err := os.Remove(u.env.Paths.Install); err != nil && !os.IsNotExist(err) {
		outln(out, "blueslip: warning:", err)
	}
	return true
}

// planLinks removes install's links that still lead to blueslip: those
// recorded, if they still point where install pointed them, and the usual
// ones in ~/.local/bin.
func (u *uninstallPlan) planLinks() {
	seen := map[string]bool{}
	var paths []string
	for _, r := range u.recs {
		if r.Kind == setup.KindLink {
			paths = append(paths, r.Target)
		}
	}
	for _, name := range linkNames() {
		paths = append(paths, filepath.Join(binDir(u.env), name))
	}
	for _, l := range paths {
		if seen[l] {
			continue
		}
		seen[l] = true
		dest, ours := isBlueslipLink(u.env, l)
		if r, ok := setup.Find(u.recs, setup.KindLink, l); ok && dest != "" {
			ours = dest == r.Value
		}
		if ours {
			u.changes = append(u.changes, setup.Change{Describe: "remove the link " + l, Apply: remove(l)})
		} else if dest != "" {
			u.kept = append(u.kept, l+" now points at "+dest)
		}
	}
}

func remove(p string) func() (setup.Record, error) {
	return func() (setup.Record, error) {
		if err := os.Remove(p); err != nil {
			return setup.Record{}, fmt.Errorf("can't remove %s: %w", p, err)
		}
		return setup.Record{}, nil
	}
}

// planGit puts each git setting back as install found it, if the owner
// hasn't changed it since; without a record, it unsets a setting that leads
// to blueslip.
func (u *uninstallPlan) planGit() {
	for _, s := range gitSettings() {
		key := s[0]
		cur, set := gitLookup(u.env, key)
		if !set {
			continue
		}
		u.planGitSetting(key, cur)
	}
}

// planGitSetting decides about one git setting that's set to cur.
func (u *uninstallPlan) planGitSetting(key, cur string) {
	r, recorded := setup.Find(u.recs, setup.KindGit, key)
	switch {
	case recorded && cur != r.Value:
		u.kept = append(u.kept, fmt.Sprintf("git's %s, changed since install to %q", key, cur))
	case recorded && r.Previous != nil:
		prev := *r.Previous
		u.changes = append(u.changes, setup.Change{
			Describe: fmt.Sprintf("git config --global %s %q (as before install)", key, prev),
			Apply:    gitApply(u.env, key, prev),
		})
	case recorded || sameFile(cur, u.env.Self) || filepath.Dir(cur) == binDir(u.env):
		u.changes = append(u.changes, setup.Change{
			Describe: "git config --global --unset " + key, Apply: gitApply(u.env, "--unset", key),
		})
	default:
		u.kept = append(u.kept, fmt.Sprintf("git's %s, which isn't Blue Slip's (%q)", key, cur))
	}
}

func gitApply(env *wrap.Env, args ...string) func() (setup.Record, error) {
	return func() (setup.Record, error) {
		if _, err := gitGlobal(env, args...); err != nil {
			return setup.Record{}, fmt.Errorf("git config %v: %w", args, err)
		}
		return setup.Record{}, nil
	}
}

// planHooks removes each agent's hook through its integration.
func (u *uninstallPlan) planHooks(out io.Writer) {
	for _, agent := range integration.All(integrationOptions(u.env)) {
		changes, err := agent.Remove()
		if err != nil {
			outf(out, "blueslip: %s's hook: %v\n", agent.Name(), err)
			continue
		}
		u.changes = append(u.changes, changes...)
	}
}

// planNotifiers removes what any notifier set up, whichever the config names now.
func (u *uninstallPlan) planNotifiers() {
	for _, k := range notify.Kinds() {
		u.changes = append(u.changes, k.New(notifyOptions(u.env)).Remove()...)
	}
}

// farewell says what uninstall keeps, and how to remove blueslip itself.
func (u *uninstallPlan) farewell(out io.Writer) {
	p := u.env.Paths
	outf(out, "kept: the config %s, the log %s and slips in %s\n", p.Config, p.Log, p.Reasons)
	bins := u.env.Self
	if n := filepath.Join(filepath.Dir(u.env.Self), appbundle.Executable); fileExists(n) {
		bins += " " + n
	}
	outf(out, "to remove blueslip itself: brew uninstall blueslip if Homebrew installed it, else rm %s\n", bins)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
