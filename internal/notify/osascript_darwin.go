//go:build darwin

package notify

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/setup"
)

// OsascriptName is the notifier that posts through osascript.
const OsascriptName = "osascript"

// testTimeout is how long the check waits for osascript.
const testTimeout = 2 * time.Second

// Osascript posts plain notifications through osascript. They come as Script
// Editor's banners, which vanish after a few seconds, but it needs no app.
type Osascript struct {
	run   func(ctx context.Context, script string) error // tests replace these
	start func(script string) error
}

func osascriptKind() Kind {
	return Kind{Name: OsascriptName, New: func(Options) Notifier { return &Osascript{} }}
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func appleScript(n Notification) string {
	return "display notification " + quote(n.Body) + " with title " + quote(n.Title) + " subtitle " + quote(n.Subtitle)
}

// Name is "osascript".
func (*Osascript) Name() string { return OsascriptName }

// Post starts osascript and doesn't wait for it.
func (o *Osascript) Post(n Notification) error {
	start := o.start
	if start == nil {
		start = startOsascript
	}
	return start(appleScript(n))
}

func startOsascript(script string) error {
	//nolint:gosec // G204: the script is built and quoted by appleScript
	cmd := exec.CommandContext(context.Background(), "osascript", "-e", script)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start osascript: %w", err)
	}
	go cmd.Wait() //nolint:errcheck // only reaps the child; its exit status doesn't matter
	return nil
}

func runOsascript(ctx context.Context, script string) error {
	//nolint:gosec // G204: the script is built and quoted by appleScript
	if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err != nil {
		return fmt.Errorf("osascript: %w", err)
	}
	return nil
}

// Setup needs nothing: osascript comes with macOS.
func (*Osascript) Setup() ([]setup.Change, error) { return nil, nil }

// Remove has nothing to take away.
func (*Osascript) Remove() []setup.Change { return nil }

// Checks posts a test notice and waits up to 2 s for osascript.
func (o *Osascript) Checks() []setup.Check {
	run := o.run
	if run == nil {
		run = runOsascript
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	script := appleScript(Notification{Title: "Blue Slip", Subtitle: "doctor", Body: "test notice"})
	if err := run(ctx, script); err != nil {
		return []setup.Check{{
			Name: noticesCheck, Detail: "osascript: " + err.Error(),
			Fix: "allow notifications for Script Editor in System Settings → Notifications",
		}}
	}
	return []setup.Check{{Name: noticesCheck, OK: true, Detail: "osascript: test notice posted"}}
}
