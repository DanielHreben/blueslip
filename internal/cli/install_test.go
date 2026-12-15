package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/appbundle"
	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/setup"
)

// ownerProc is the owner typing in Terminal.
type ownerProc struct{}

func (ownerProc) Ancestors(int) ([]procinfo.Proc, error) {
	return []procinfo.Proc{{PID: 2, Name: "zsh"}, {PID: 1, Name: appTerminal}}, nil
}
func (ownerProc) HasTTY() bool { return true }

const hookCommandSuffix = " hook claude-code"

func (w *setupWorld) link(name string) string { return filepath.Join(w.home, ".local", "bin", name) }

func (w *setupWorld) settingsPath() string { return filepath.Join(w.home, ".claude", "settings.json") }

// withClaude makes ~/.claude, so Claude Code is found, with settings if body isn't empty.
func (w *setupWorld) withClaude(t *testing.T, body string) *setupWorld {
	t.Helper()
	mustMkdirAll(t, filepath.Join(w.home, ".claude"), 0o700)
	if body != "" {
		if err := os.WriteFile(w.settingsPath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *setupWorld) install(t *testing.T, answers string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	Install(&w.env, args, strings.NewReader(answers), &out)
	return out.String()
}

func TestInstallRecordsChanges(t *testing.T) {
	w := newSetup(t)
	mustGit(t, "config", "--file", filepath.Join(w.home, ".gitconfig"), keySSHCommand, sshVerbose)
	w.install(t, "", flagYes)
	recs, err := setup.LoadRecords(w.env.Paths.Install)
	if err != nil || len(recs) != 7 {
		t.Fatalf("records %+v, %v", recs, err)
	}
	w.assertGitRecords(t, recs)
	if r, ok := setup.Find(recs, setup.KindLink, w.link(linkSCP)); !ok || r.Value != w.self {
		t.Errorf("link record %+v", r)
	}
}

// assertGitRecords checks install recorded git's settings as they were before it.
func (w *setupWorld) assertGitRecords(t *testing.T, recs []setup.Record) {
	t.Helper()
	r, ok := setup.Find(recs, setup.KindGit, keySSHCommand)
	if !ok || r.Previous == nil || *r.Previous != sshVerbose || r.Value != w.link(linkSSH) {
		t.Errorf("git record %+v", r)
	}
	if r, ok := setup.Find(recs, setup.KindGit, keySignProgram); !ok || r.Previous != nil {
		t.Errorf("unset setting recorded as %+v", r)
	}
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	if out := w.install(t, "", flagYes); strings.Contains(out, "will:") {
		t.Errorf("a second install changed something:\n%s", out)
	}
}

func TestInstallLinksToThePathRun(t *testing.T) {
	w := newSetup(t)
	brew := filepath.Join(w.home, "brew", "bin", "blueslip")
	mustMkdirAll(t, filepath.Dir(brew), 0o755)
	if err := os.Symlink(w.self, brew); err != nil {
		t.Fatal(err)
	}
	w.env.Invoked = brew
	w.install(t, "", flagYes)
	if dest, err := os.Readlink(w.link(linkSSH)); err != nil || dest != brew {
		t.Fatalf("ssh → %q, %v", dest, err)
	}
	w.env.Invoked = w.link(linkSelf) // run through install's own link: keep its target
	if out := w.install(t, "", flagYes); strings.Contains(out, "will:") {
		t.Errorf("relinked:\n%s", out)
	}
}

func TestInstallRelinksABlueslipAnUpgradeRemoved(t *testing.T) {
	w := newSetup(t)
	mustMkdirAll(t, filepath.Join(w.home, ".local", "bin"), 0o755)
	old := filepath.Join(w.home, "Cellar", "0.3", "bin", "blueslip")
	for _, name := range []string{linkSSH, linkSelf} { // blueslip's own link too: it mustn't become the target
		if err := os.Symlink(old, w.link(name)); err != nil {
			t.Fatal(err)
		}
	}
	out := w.install(t, "", flagYes)
	want := "link " + w.link(linkSSH) + " → " + w.self + " (was → " + old + ")"
	if dest, err := os.Readlink(w.link(linkSSH)); err != nil || dest != w.self || !strings.Contains(out, want) {
		t.Fatalf("ssh → %q, %v, no %q:\n%s", dest, err, want, out)
	}
}

func TestInstallOffersEachHook(t *testing.T) {
	w := newSetup(t).withClaude(t, `{"model": "opus"}`)
	out := w.install(t, "y\nn\n")
	if !strings.Contains(out, "Add this hook? [y/N]") || !strings.Contains(out, "hook skipped") {
		t.Fatalf("no question:\n%s", out)
	}
	if strings.Contains(mustRead(t, w.settingsPath()), "hook claude-code") {
		t.Fatal("added after a no")
	}
	if !strings.Contains(out, "warn hook claude-code") {
		t.Errorf("doctor doesn't list the hook:\n%s", out)
	}
	out = w.install(t, "y\n")
	settings := mustRead(t, w.settingsPath())
	if !strings.Contains(settings, w.link(linkSelf)+hookCommandSuffix) || !strings.Contains(settings, `"model": "opus"`) {
		t.Fatalf("settings:\n%s\n%s", settings, out)
	}
	if !strings.Contains(out, "ok   hook claude-code") {
		t.Errorf("doctor:\n%s", out)
	}
	if out := w.install(t, ""); strings.Contains(out, "Add this hook?") {
		t.Errorf("asked again:\n%s", out)
	}
}

func TestInstallHookInUnreadableSettings(t *testing.T) {
	w := newSetup(t).withClaude(t, "{ not json")
	out := w.install(t, "", flagYes)
	if !strings.Contains(out, "add this to") || mustRead(t, w.settingsPath()) != "{ not json" {
		t.Fatalf("out:\n%s", out)
	}
}

func TestInstallYesAddsHooks(t *testing.T) {
	w := newSetup(t).withClaude(t, "")
	w.install(t, "", flagYes)
	if !strings.Contains(mustRead(t, w.settingsPath()), hookCommandSuffix) {
		t.Fatal("no hook")
	}
	recs, err := setup.LoadRecords(w.env.Paths.Install)
	if r, ok := setup.Find(recs, setup.KindHook, claudeCodeArg); err != nil || !ok || r.Value != w.settingsPath() {
		t.Fatalf("hook record %+v, %v", r, err)
	}
}

func TestUninstallUndoesInstall(t *testing.T) {
	w := newSetup(t).withClaude(t, `{"model": "opus"}`)
	gitconfig := filepath.Join(w.home, ".gitconfig")
	mustGit(t, "config", "--file", gitconfig, keySSHCommand, sshVerbose)
	w.install(t, "", flagYes)
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	for _, name := range linkNames() {
		if _, err := os.Lstat(w.link(name)); !os.IsNotExist(err) {
			t.Errorf("%s still there", name)
		}
	}
	if got := w.gitGet(t, keySSHCommand); got != sshVerbose {
		t.Errorf("core.sshCommand %q", got)
	}
	if got := w.gitGet(t, keySignProgram); got != "" {
		t.Errorf("gpg.ssh.program %q", got)
	}
	if got := mustRead(t, w.settingsPath()); strings.Contains(got, "hook") || !strings.Contains(got, "opus") {
		t.Errorf("settings %s", got)
	}
	if strings.Contains(out.String(), "warning") {
		t.Errorf("warned:\n%s", out.String())
	}
	w.assertGone(t, out.String())
}

// assertGone checks what's left after uninstall: no record, and the farewell said.
func (w *setupWorld) assertGone(t *testing.T, out string) {
	t.Helper()
	if _, err := os.Stat(w.env.Paths.Install); !os.IsNotExist(err) {
		t.Error("record kept")
	}
	for _, want := range []string{"kept: the config", "rm " + w.self} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
}

func TestUninstallLeavesWhatChanged(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	gitconfig := filepath.Join(w.home, ".gitconfig")
	mustGit(t, "config", "--file", gitconfig, keySSHCommand, "ssh -4")
	other := filepath.Join(w.home, "other", "blueslip") // a blueslip, but not the one install linked
	w.relink(t, linkSCP, "/usr/bin/scp")
	w.relink(t, linkSFTP, other)
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if w.gitGet(t, keySSHCommand) != "ssh -4" {
		t.Error("the owner's git setting changed")
	}
	for name, want := range map[string]string{linkSCP: "/usr/bin/scp", linkSFTP: other} {
		if dest, err := os.Readlink(w.link(name)); err != nil || dest != want {
			t.Errorf("the owner's %s link changed", name)
		}
	}
	for _, want := range []string{
		"left alone: git's core.sshCommand",
		"left alone: " + w.link(linkSCP),
		"left alone: " + w.link(linkSFTP) + " now points at " + other,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q:\n%s", want, out.String())
		}
	}
}

func TestUninstallWithoutRecord(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	mustGit(t, "config", "--file", filepath.Join(w.home, ".gitconfig"), keySignProgram, "/opt/other-sign")
	if err := os.Remove(w.env.Paths.Install); err != nil {
		t.Fatal(err)
	}
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, nil, strings.NewReader("y\n"), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if _, err := os.Lstat(w.link(linkSSH)); !os.IsNotExist(err) || w.gitGet(t, keySSHCommand) != "" {
		t.Errorf("Blue Slip's changes stayed:\n%s", out.String())
	}
	if w.gitGet(t, keySignProgram) != "/opt/other-sign" || !strings.Contains(out.String(), "isn't Blue Slip's") {
		t.Errorf("someone else's setting:\n%s", out.String())
	}
	out.Reset()
	if code := Uninstall(&w.env, nil, strings.NewReader(""), &out); code != 0 ||
		!strings.Contains(out.String(), "nothing of Blue Slip's left") {
		t.Errorf("second uninstall: exit %d:\n%s", code, out.String())
	}
}

func TestUninstallRefusesAgentsAndNo(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	var errOut bytes.Buffer
	w.env.Stderr = &errOut
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &bytes.Buffer{}); code != exitFailed ||
		!strings.Contains(errOut.String(), "owner's own terminal") {
		t.Fatalf("agent: exit %d: %s", code, errOut.String())
	}
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, nil, strings.NewReader("n\n"), &out); code != exitFailed {
		t.Fatalf("no: exit %d", code)
	}
	if _, err := os.Lstat(w.link(linkSSH)); err != nil {
		t.Error("changed after a no")
	}
}

// withLockedGitConfig points GIT_CONFIG_GLOBAL into a read-only folder: git reads it but can't change it.
func (w *setupWorld) withLockedGitConfig(t *testing.T, body string) {
	t.Helper()
	dir := filepath.Join(w.home, "gitdir")
	mustMkdirAll(t, dir, 0o755)
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lockDir(t, dir)
	w.setenv(envGitConfig, path)
}

// setenv gives the env's variable k the value v, keeping the others.
func (w *setupWorld) setenv(k, v string) {
	getenv := w.env.Getenv
	w.env.Getenv = func(name string) string {
		if name == k {
			return v
		}
		return getenv(name)
	}
}

// relink points the link name in ~/.local/bin at dest instead.
func (w *setupWorld) relink(t *testing.T, name, dest string) {
	t.Helper()
	if err := os.Remove(w.link(name)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, w.link(name)); err != nil {
		t.Fatal(err)
	}
}

func TestInstallStopsWhenAStepFails(t *testing.T) {
	for _, c := range []struct {
		name    string
		breakIt func(t *testing.T, w *setupWorld)
		want    string
	}{
		{"old link stuck", func(t *testing.T, w *setupWorld) {
			t.Helper()
			mustMkdirAll(t, filepath.Dir(w.link(linkSSH)), 0o755)
			if err := os.Symlink(filepath.Join(w.home, "old", "blueslip"), w.link(linkSSH)); err != nil {
				t.Fatal(err)
			}
			lockDir(t, filepath.Dir(w.link(linkSSH)))
		}, "can't replace"},
		{"no bin folder", func(t *testing.T, w *setupWorld) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(w.home, ".local"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, "mkdir"},
		{"bin folder read-only", func(t *testing.T, w *setupWorld) {
			t.Helper()
			mustMkdirAll(t, filepath.Dir(w.link(linkSSH)), 0o755)
			lockDir(t, filepath.Dir(w.link(linkSSH)))
		}, "can't link"},
		{"git config read-only", func(t *testing.T, w *setupWorld) {
			t.Helper()
			w.withLockedGitConfig(t, "")
		}, "git config " + keySignProgram},
	} {
		w := newSetup(t)
		c.breakIt(t, w)
		if out := w.install(t, "", flagYes); !strings.Contains(out, c.want) || strings.Contains(out, "ok   config") {
			t.Errorf("%s: no %q, or went on to doctor:\n%s", c.name, c.want, out)
		}
	}
}

// withBadRecord makes the install record a folder with something in it: it can't be read, replaced or removed.
func (w *setupWorld) withBadRecord(t *testing.T) {
	t.Helper()
	mustMkdirAll(t, filepath.Join(w.env.Paths.Install, "in-the-way"), 0o755)
}

func TestInstallAndUninstallWarnAboutABadRecord(t *testing.T) {
	w := newSetup(t)
	w.withBadRecord(t)
	out := w.install(t, "", flagYes)
	for _, want := range []string{"warning: can't read", "warning: can't write"} {
		if !strings.Contains(out, want) {
			t.Errorf("install: no %q:\n%s", want, out)
		}
	}
	w.env.Proc = ownerProc{}
	var uout bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &uout); code != 0 {
		t.Fatalf("exit %d:\n%s", code, uout.String())
	}
	for _, want := range []string{"warning: can't read", "(undoing only what clearly belongs", "warning: remove"} {
		if !strings.Contains(uout.String(), want) {
			t.Errorf("uninstall: no %q:\n%s", want, uout.String())
		}
	}
}

// errProc can't list a process's ancestors.
type errProc struct{ proc }

func (errProc) Ancestors(int) ([]procinfo.Proc, error) { return nil, errBroken }

func TestUninstallRefusesWhenItCantTellWhoAsks(t *testing.T) {
	w := newSetup(t)
	w.env.Proc = errProc{}
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &bytes.Buffer{}); code != exitFailed {
		t.Fatalf("exit %d", code)
	}
}

func TestUninstallStopsWhenAStepFails(t *testing.T) {
	for _, c := range []struct {
		name    string
		breakIt func(t *testing.T, w *setupWorld)
		want    string
	}{
		{"link", func(t *testing.T, w *setupWorld) {
			t.Helper()
			lockDir(t, filepath.Dir(w.link(linkSSH)))
		}, "can't remove"},
		{"git", func(t *testing.T, w *setupWorld) {
			t.Helper()
			w.withLockedGitConfig(t, "[gpg \"ssh\"]\n\tprogram = "+w.link(linkSign)+"\n")
		}, "git config [--unset " + keySignProgram + "]"},
	} {
		w := newSetup(t)
		w.install(t, "", flagYes)
		c.breakIt(t, w)
		w.env.Proc = ownerProc{}
		var out bytes.Buffer
		if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != exitFailed ||
			!strings.Contains(out.String(), c.want) {
			t.Errorf("%s: exit %d, no %q:\n%s", c.name, code, c.want, out.String())
		}
	}
}

func TestUninstallReportsAHookItCantRead(t *testing.T) {
	w := newSetup(t).withClaude(t, "{ not json")
	w.install(t, "", flagYes)
	notifier := filepath.Join(filepath.Dir(w.self), appbundle.Executable)
	mustWriteExecutable(t, notifier, "#!/bin/sh\n")
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	for _, want := range []string{claudeCodeArg + "'s hook:", "rm " + w.self + " " + notifier} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q:\n%s", want, out.String())
		}
	}
}

func TestUninstallRemovesARecordedLinkElsewhere(t *testing.T) {
	w := newSetup(t)
	w.install(t, "", flagYes)
	elsewhere := filepath.Join(w.home, "other-bin", linkSSH)
	mustMkdirAll(t, filepath.Dir(elsewhere), 0o755)
	if err := os.Symlink(w.self, elsewhere); err != nil {
		t.Fatal(err)
	}
	recs, err := setup.LoadRecords(w.env.Paths.Install)
	if err != nil {
		t.Fatal(err)
	}
	recs = setup.Add(recs, setup.Record{Kind: setup.KindLink, Target: elsewhere, Value: w.self})
	if err := setup.SaveRecords(w.env.Paths.Install, recs); err != nil {
		t.Fatal(err)
	}
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if _, err := os.Lstat(elsewhere); !os.IsNotExist(err) {
		t.Errorf("%s still there:\n%s", elsewhere, out.String())
	}
}

// Without a record, a git setting that names blueslip itself, outside ~/.local/bin, is still Blue Slip's.
func TestUninstallWithoutRecordUnsetsAPathToBlueslip(t *testing.T) {
	w := newSetup(t)
	mustGit(t, "config", "--file", filepath.Join(w.home, ".gitconfig"), keySSHCommand, w.self)
	w.env.Proc = ownerProc{}
	var out bytes.Buffer
	if code := Uninstall(&w.env, []string{flagYes}, strings.NewReader(""), &out); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if got := w.gitGet(t, keySSHCommand); got != "" {
		t.Errorf("core.sshCommand %q:\n%s", got, out.String())
	}
}
