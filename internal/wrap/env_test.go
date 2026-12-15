package wrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/notify"
)

// fakeHome points HOME, and the XDG folders, at a new temp folder.
func fakeHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME"} {
		t.Setenv(v, "")
	}
	return home
}

func TestNewEnv(t *testing.T) {
	fakeHome(t)
	e := NewEnv("test")
	if e.CfgErr != nil {
		t.Fatalf("fault %v", e.CfgErr)
	}
	if e.Store == nil || e.Notifier == nil || e.Self == "" || e.Wd == "" || e.Version != "test" {
		t.Fatalf("env %+v", e)
	}
	if !fileExists(e.Paths.Marks) {
		t.Error("no marks folder")
	}
}

func TestNewEnvCantCreateItsFolders(t *testing.T) {
	fakeHome(t)
	data := config.DefaultPaths().DataDir
	mkdirAll(t, filepath.Dir(data), permPrivateDir)
	writeFile(t, data, nil, permPrivate) // a file where the data folder goes
	e := NewEnv("test")
	if e.CfgErr == nil || !strings.Contains(e.CfgErr.Error(), "marks") || e.Store != nil {
		t.Fatalf("fault %v, store %v", e.CfgErr, e.Store)
	}
}

func TestOpenNotifierFallsBackToNone(t *testing.T) {
	n, err := openNotifier("nope", notify.Options{})
	if err == nil {
		t.Error("no error for an unknown notifier")
	}
	if _, ok := n.(notify.None); !ok {
		t.Errorf("notifier %T", n)
	}
}

func TestNotifyOptions(t *testing.T) {
	home := fakeHome(t)
	self := filepath.Join(home, "cellar", "blueslip")
	mkdirAll(t, filepath.Dir(self), permDir)
	writeFile(t, self, nil, permExecutable)
	e := Env{Self: self}
	if o := e.notifyOptions(); o.Home != home || o.Blueslip != self {
		t.Errorf("no link: %+v", o)
	}
	link := filepath.Join(home, ".local", "bin", "blueslip")
	mkdirAll(t, filepath.Dir(link), permDir)
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	if o := e.notifyOptions(); o.Blueslip != link {
		t.Errorf("link: %+v", o)
	}
	t.Setenv("HOME", "")
	if o := e.notifyOptions(); o.Home != "/" {
		t.Errorf("no home: %+v", o)
	}
}

func TestLocateFailures(t *testing.T) {
	fail := func() (string, error) { return "", errBroken }
	var e Env
	if errs := e.locate(fail, fail); len(errs) != 2 || e.Self != "" || e.Wd != "" {
		t.Fatalf("errors %v, env %+v", errs, e)
	}
}

func TestLocateResolvesLinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(root, "blueslip")
	writeFile(t, self, nil, permExecutable)
	link := filepath.Join(root, "ssh")
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	var e Env
	errs := e.locate(func() (string, error) { return link, nil }, func() (string, error) { return root, nil })
	if len(errs) != 0 || e.Self != self || e.Wd != root {
		t.Fatalf("errors %v, env %+v", errs, e)
	}
}

func TestSameFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	writeFile(t, p, nil, permFile)
	missing := p + ".missing"
	other := filepath.Join(filepath.Dir(p), "g")
	writeFile(t, other, nil, permFile)
	if !sameFile(p, p) {
		t.Error("a file isn't itself")
	}
	if sameFile(p, other) {
		t.Error("two files are one")
	}
	if sameFile(p, missing) || sameFile(missing, p) || sameFile(missing, missing) {
		t.Error("a missing file matched")
	}
}
