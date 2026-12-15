//go:build darwin

package notify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/appbundle"
)

const (
	testVersion = "1.2.3"
	notifyBin   = "notifier binary"
)

// testApp is an App in a temp home whose blueslip-notify sits next to a fake
// blueslip, with a builder that runs no tools.
func testApp(t *testing.T) *App {
	t.Helper()
	home := t.TempDir()
	self := filepath.Join(home, "bin", "blueslip")
	if err := os.MkdirAll(filepath.Dir(self), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(self), appbundle.Executable), []byte(notifyBin), 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewApp(Options{Home: home, Self: self, Blueslip: "/stable/blueslip", Version: testVersion})
	a.builder = appbundle.Builder{AllowTemp: true, Run: func(string, ...string) error { return nil }}
	a.check = func() (string, error) { return "authorized\n", nil }
	return a
}

func TestAppPostLaunchesTheBundle(t *testing.T) {
	var got []string
	a := testApp(t)
	a.start = func(name string, args ...string) error { got = append([]string{name}, args...); return nil }
	if err := a.Post(Notification{Title: testTitle, Subtitle: "claude · infra", Body: "why\nssh server"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"open", "-g", "-n", a.Path, "--args", "post", testTitle, "claude · infra", "why\nssh server", "/stable/blueslip",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") || a.Name() != AppName {
		t.Fatalf("got %q", got)
	}
}

// mustBuild runs the app's setup, which must be one change, and applies it.
func mustBuild(t *testing.T, a *App) {
	t.Helper()
	changes, err := a.Setup()
	if err != nil || len(changes) != 1 || !strings.Contains(changes[0].Describe, "build "+a.Path) {
		t.Fatalf("setup: %v %v", changes, err)
	}
	rec, err := changes[0].Apply()
	if err != nil || rec.Target != AppName || rec.Value != a.Path {
		t.Fatalf("apply: %+v %v", rec, err)
	}
}

// setupCount is how many changes the app's setup wants.
func setupCount(t *testing.T, a *App) int {
	t.Helper()
	changes, err := a.Setup()
	if err != nil {
		t.Fatal(err)
	}
	return len(changes)
}

func TestAppSetupBuildsOnlyWhenNeeded(t *testing.T) {
	a := testApp(t)
	mustBuild(t, a)
	if n := setupCount(t, a); n != 0 {
		t.Fatalf("current app: %d changes", n)
	}
	a.version = "9.9.9"
	if n := setupCount(t, a); n != 1 {
		t.Fatalf("other version: %d changes", n)
	}
	a.version = testVersion
	if err := os.WriteFile(a.notifier, []byte("newer binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := setupCount(t, a); n != 1 {
		t.Fatalf("other binary: %d changes", n)
	}
}

func TestAppSetupRebuildsWithoutItsBinary(t *testing.T) {
	a := testApp(t)
	if err := os.WriteFile(a.notifier, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mustBuild(t, a)
	if err := os.Remove(filepath.Join(a.Path, "Contents", "MacOS", appbundle.Executable)); err != nil {
		t.Fatal(err)
	}
	if n := setupCount(t, a); n != 1 {
		t.Fatalf("app without its binary: %d changes", n)
	}
}

func TestAppSetupWithoutNotifierBinary(t *testing.T) {
	a := testApp(t)
	if err := os.Remove(a.notifier); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Setup(); err == nil || !strings.Contains(err.Error(), "cmd/blueslip-notify") {
		t.Fatalf("got %v", err)
	}
}

func TestAppBuildFails(t *testing.T) {
	a := testApp(t)
	a.builder.Run = func(string, ...string) error { return errors.New("codesign refused") }
	changes, err := a.Setup()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := changes[0].Apply(); err == nil || !strings.Contains(err.Error(), "codesign refused") {
		t.Fatalf("got %v", err)
	}
	blocked := testApp(t)
	if err := os.WriteFile(filepath.Dir(blocked.Path), nil, 0o600); err != nil { // a file where ~/Applications goes
		t.Fatal(err)
	}
	if _, err := blocked.build(); err == nil {
		t.Fatal("no error when ~/Applications can't be made")
	}
}

func TestAppChecksMissingApp(t *testing.T) {
	cs := testApp(t).Checks()
	if len(cs) != 1 || cs[0].OK || !strings.Contains(cs[0].Detail, "missing") || cs[0].Fix != fixInstall {
		t.Fatalf("got %+v", cs)
	}
}

func TestAppChecksStaleApp(t *testing.T) {
	a := testApp(t)
	mustBuild(t, a)
	a.version = "9.9.9"
	cs := a.Checks()
	if len(cs) != 1 || cs[0].OK || !strings.Contains(cs[0].Detail, "built for "+testVersion+", not 9.9.9") {
		t.Fatalf("got %+v", cs)
	}
}

func TestAppChecksPermission(t *testing.T) {
	a := testApp(t)
	mustBuild(t, a)
	cs := a.Checks()
	if len(cs) != 2 || !cs[0].OK || !cs[1].OK || cs[1].Detail != "notifications allowed" {
		t.Fatalf("allowed: %+v", cs)
	}
	a.check = func() (string, error) { return "denied\n", nil }
	if cs = a.Checks(); cs[1].OK || !strings.Contains(cs[1].Fix, "System Settings") {
		t.Fatalf("denied: %+v", cs)
	}
}

func TestAppAllowedReportsPermission(t *testing.T) {
	for out, wantErr := range map[string]string{
		"authorized\n":     "",
		"denied\n":         "are off",
		"not-determined\n": "not allowed yet",
		"":                 "no answer",
		"something else":   "something else",
	} {
		a := &App{Path: "/A/BlueSlip.app", check: func() (string, error) { return out, nil }}
		err := a.allowed()
		if (wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), wantErr)) {
			t.Errorf("%q: err %v", out, err)
		}
	}
	a := &App{Path: "/A/BlueSlip.app", check: func() (string, error) { return "", errors.New("boom") }}
	if a.allowed() == nil {
		t.Error("check error swallowed")
	}
}

func TestAppRunCheckWithoutApp(t *testing.T) {
	a := &App{Path: filepath.Join(t.TempDir(), "Missing.app")}
	if _, err := a.runCheck(); err == nil {
		t.Fatal("no error for a missing app")
	}
}

func TestAppRemove(t *testing.T) {
	a := testApp(t)
	if changes := a.Remove(); changes != nil {
		t.Fatalf("no app: %v", changes)
	}
	mustBuild(t, a)
	changes := a.Remove()
	if len(changes) != 1 || changes[0].Describe != "remove "+a.Path {
		t.Fatalf("got %v", changes)
	}
	if _, err := changes[0].Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Fatal("the app is still there")
	}
}

func TestNewAppRunsTheRealPrograms(t *testing.T) {
	a := NewApp(Options{Home: t.TempDir()})
	if a.start == nil || a.check == nil || a.builder.Run == nil {
		t.Fatal("a program is missing")
	}
}

func TestRunTool(t *testing.T) {
	if err := runTool("/bin/sh", "-c", "exit 0"); err != nil {
		t.Fatal(err)
	}
	if err := runTool("/bin/sh", "-c", "echo no such key >&2; exit 1"); err == nil ||
		!strings.HasSuffix(err.Error(), ": no such key") {
		t.Fatalf("got %v", err)
	}
}

func TestStartDetached(t *testing.T) {
	if err := startDetached("/bin/sh", "-c", "exit 0"); err != nil {
		t.Fatal(err)
	}
	err := startDetached(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.HasPrefix(err.Error(), "start ") {
		t.Fatalf("got %v", err)
	}
}

// wantDeadline fails unless ctx is live and ends about d from now.
func wantDeadline(ctx context.Context, t *testing.T, d time.Duration) {
	t.Helper()
	end, ok := ctx.Deadline()
	if left := time.Until(end); !ok || ctx.Err() != nil || left > d || left < d-time.Second {
		t.Errorf("deadline in %s, want %s", left, d)
	}
}

func TestAnswer(t *testing.T) {
	got, err := answer(func(ctx context.Context, out string) error {
		wantDeadline(ctx, t, time.Minute)
		return os.WriteFile(out, []byte("authorized"), 0o600)
	})
	if err != nil || got != "authorized" {
		t.Fatalf("answer %q, %v", got, err)
	}
	for want, open := range map[string]func(context.Context, string) error{
		"open: ":        func(context.Context, string) error { return errors.New("no app") },
		"read answer: ": func(context.Context, string) error { return nil },
	} {
		if _, err := answer(open); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	if _, err := answer(nil); err == nil || !strings.HasPrefix(err.Error(), "make temp dir: ") {
		t.Fatalf("got %v", err)
	}
}

func TestAppRemoveFails(t *testing.T) {
	a := testApp(t)
	mustBuild(t, a)
	apps := filepath.Dir(a.Path)
	//nolint:gosec // G302: read-only, so the app in it can't be removed
	if err := os.Chmod(apps, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		//nolint:gosec // G302: the test's own folder, made writable again so it can be removed
		if err := os.Chmod(apps, 0o700); err != nil {
			t.Error(err)
		}
	})
	changes := a.Remove()
	if len(changes) != 1 {
		t.Fatalf("got %v", changes)
	}
	if _, err := changes[0].Apply(); err == nil || !strings.HasPrefix(err.Error(), "can't remove ") {
		t.Fatalf("got %v", err)
	}
}
