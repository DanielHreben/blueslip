//go:build darwin

package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/appbundle"
	"github.com/DanielHreben/blueslip/internal/setup"
)

// AppName is the notifier that posts through BlueSlip.app.
const AppName = "app"

const (
	// checkTimeout leaves room for the owner to answer macOS's notification prompt.
	checkTimeout = 60 * time.Second
	// sharedDirMode is for ~/Applications, which the Dock and Finder must traverse.
	sharedDirMode = 0o755
	appCheck      = "BlueSlip.app"
	fixInstall    = "run 'blueslip install'"
)

// App posts through BlueSlip.app, so notifications are the app's own: they
// stay until closed, and "Show log" (or a click) runs `blueslip log --show`.
type App struct {
	Path     string // …/BlueSlip.app
	notifier string // the blueslip-notify binary the app is built from
	blueslip string // what a click runs to show the log
	version  string

	start   func(name string, args ...string) error // tests replace these
	check   func() (string, error)
	builder appbundle.Builder
}

func appKind() Kind {
	return Kind{Name: AppName, New: func(o Options) Notifier { return NewApp(o) }}
}

// NewApp returns the BlueSlip.app notifier: the app in ~/Applications, built
// from the blueslip-notify next to blueslip.
func NewApp(o Options) *App {
	a := &App{
		Path:     filepath.Join(o.Home, "Applications", "BlueSlip.app"),
		notifier: filepath.Join(filepath.Dir(o.Self), appbundle.Executable),
		blueslip: o.Blueslip,
		version:  o.Version,
		start:    startDetached,
		builder:  appbundle.Builder{Run: runTool},
	}
	a.check = a.runCheck
	return a
}

// runTool runs one of the build tools (codesign, lsregister) by name.
func runTool(name string, args ...string) error {
	out, err := exec.CommandContext(context.Background(), name, args...).CombinedOutput() //nolint:gosec // G204: see above
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Name is "app".
func (*App) Name() string { return AppName }

// Post launches the app in the background to post n, without waiting.
func (a *App) Post(n Notification) error {
	return a.start("open", "-g", "-n", a.Path, "--args", "post", n.Title, n.Subtitle, n.Body, a.blueslip)
}

func startDetached(name string, args ...string) error {
	//nolint:gosec // G204: running programs with variable arguments is this tool's purpose
	cmd := exec.CommandContext(context.Background(), name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", name, err)
	}
	go cmd.Wait() //nolint:errcheck // only reaps the child; its exit status doesn't matter
	return nil
}

// Setup builds the app when it's missing, or wasn't built from this
// blueslip-notify and version.
func (a *App) Setup() ([]setup.Change, error) {
	if _, err := os.Stat(a.notifier); err != nil {
		return nil, fmt.Errorf("no %s next to blueslip (%s); install it with: "+
			"go install github.com/DanielHreben/blueslip/cmd/blueslip-notify@latest", appbundle.Executable, a.notifier)
	}
	if a.current() {
		return nil, nil
	}
	return []setup.Change{{
		Describe: "build " + a.Path + " (notifications; macOS asks once to allow them)",
		Apply:    a.build,
	}}, nil
}

// Remove deletes the app, if it's one Blue Slip built.
func (a *App) Remove() []setup.Change {
	if !appbundle.IsOurs(a.Path) {
		return nil
	}
	return []setup.Change{{
		Describe: "remove " + a.Path,
		Apply: func() (setup.Record, error) {
			if err := os.RemoveAll(a.Path); err != nil {
				return setup.Record{}, fmt.Errorf("can't remove %s: %w", a.Path, err)
			}
			return setup.Record{Kind: setup.KindNotifier, Target: AppName, Value: a.Path}, nil
		},
	}}
}

// Checks checks that the app is there and built for this version (decision
// 0028), then asks it whether notifications are allowed.
func (a *App) Checks() []setup.Check {
	v, err := appbundle.Version(a.Path)
	switch {
	case err != nil:
		return []setup.Check{{
			Name: appCheck, Detail: a.Path + " is missing, so no notices are shown", Fix: fixInstall,
		}}
	case v != a.version:
		return []setup.Check{{
			Name: appCheck, Detail: fmt.Sprintf("%s was built for %s, not %s", a.Path, v, a.version), Fix: fixInstall,
		}}
	}
	cs := []setup.Check{{Name: appCheck, OK: true, Detail: a.Path}}
	if err := a.allowed(); err != nil {
		return append(cs, setup.Check{
			Name: noticesCheck, Detail: err.Error(),
			Fix: "System Settings → Notifications → Blue Slip: Allow notifications, style Alerts",
		})
	}
	return append(cs, setup.Check{Name: noticesCheck, OK: true, Detail: "notifications allowed"})
}

// current reports whether the app was built from this blueslip-notify and version.
func (a *App) current() bool {
	if v, err := appbundle.Version(a.Path); err != nil || v != a.version {
		return false
	}
	built, err1 := os.ReadFile(filepath.Join(a.Path, "Contents", "MacOS", appbundle.Executable))
	source, err2 := os.ReadFile(a.notifier)
	return err1 == nil && err2 == nil && bytes.Equal(built, source)
}

func (a *App) build() (setup.Record, error) {
	//nolint:gosec // G301: ~/Applications is meant to be traversable by the Dock and Finder
	if err := os.MkdirAll(filepath.Dir(a.Path), sharedDirMode); err != nil {
		return setup.Record{}, fmt.Errorf("can't create %s: %w", filepath.Dir(a.Path), err)
	}
	if err := a.builder.Build(a.Path, a.notifier, a.version); err != nil {
		return setup.Record{}, fmt.Errorf("building the app: %w", err)
	}
	return setup.Record{Kind: setup.KindNotifier, Target: AppName, Value: a.Path}, nil
}

// allowed asks the app whether notifications are allowed (the first time,
// macOS asks the owner).
func (a *App) allowed() error {
	out, err := a.check()
	if err != nil {
		return fmt.Errorf("%s didn't answer: %w", a.Path, err)
	}
	switch strings.TrimSpace(out) {
	case "authorized":
		return nil
	case "denied":
		return errors.New("notifications for Blue Slip are off")
	case "not-determined":
		return errors.New("notifications for Blue Slip are not allowed yet: answer macOS's prompt, then run doctor again")
	case "":
		return fmt.Errorf("%s gave no answer", a.Path)
	}
	return fmt.Errorf("%s: %s", a.Path, strings.TrimSpace(out))
}

// runCheck asks the app whether notifications are allowed.
func (a *App) runCheck() (string, error) {
	return answer(func(ctx context.Context, out string) error {
		//nolint:gosec // G204: a.Path is the app bundle this notifier was configured with
		return exec.CommandContext(ctx, "open", "-W", "-n", "--stdout", out, a.Path, "--args", "check").Run()
	})
}

// answer has open write the app's answer to a new file, and reads it.
func answer(open func(ctx context.Context, out string) error) (string, error) {
	// open --stdout doesn't write into a file that already exists: give it a new path
	dir, err := os.MkdirTemp("", "blueslip-check-")
	if err != nil {
		return "", fmt.Errorf("make temp dir: %w", err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck // best-effort cleanup of a temp dir
	out := filepath.Join(dir, "out")
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	if err = open(ctx, out); err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	b, err := os.ReadFile(out) //nolint:gosec // G304: out is inside the temp dir made above
	if err != nil {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return string(b), nil
}
