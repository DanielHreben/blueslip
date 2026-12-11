package notify

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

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
	cmd := exec.Command("osascript", "-e", appleScript(n))
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// Test posts a test notice and waits up to 2 s.
func (macOS) Test() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "osascript", "-e", appleScript(Notification{Title: "Blue Slip", Subtitle: "doctor", Body: "test notice"})).Run()
}
