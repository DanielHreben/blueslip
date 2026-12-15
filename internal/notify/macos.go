package notify

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// testTimeout is how long Test waits for osascript.
const testTimeout = 2 * time.Second

type macOS struct{}

// NewMacOS returns a notifier using osascript (no app bundle needed).
func NewMacOS() Notifier { return macOS{} }

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func appleScript(n Notification) string {
	return "display notification " + quote(n.Body) + " with title " + quote(n.Title) + " subtitle " + quote(n.Subtitle)
}

// Post starts osascript and doesn't wait for it.
func (macOS) Post(n Notification) error {
	//nolint:gosec // the script is built and quoted by appleScript
	cmd := exec.CommandContext(context.Background(), "osascript", "-e", appleScript(n))
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start osascript: %w", err)
	}
	go cmd.Wait() //nolint:errcheck // only reaps the child; its exit status doesn't matter
	return nil
}

// Test posts a test notice and waits up to 2 s.
func (macOS) Test() error {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	script := appleScript(Notification{Title: "Blue Slip", Subtitle: "doctor", Body: "test notice"})
	//nolint:gosec // the script is built and quoted by appleScript
	if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err != nil {
		return fmt.Errorf("osascript: %w", err)
	}
	return nil
}
