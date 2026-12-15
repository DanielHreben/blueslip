package notify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// checkTimeout leaves room for the owner to answer macOS's notification prompt.
const checkTimeout = 60 * time.Second

// App posts through BlueSlip.app, so notifications are the app's own: they
// stay until closed, and "Show log" (or a click) opens the log.
type App struct {
	Path string // …/BlueSlip.app
	Log  string // the request log, opened by "Show log"

	start func(name string, args ...string) error // tests replace these
	check func() (string, error)
}

// NewApp returns the BlueSlip.app notifier.
func NewApp(path, log string) *App { return &App{Path: path, Log: log} }

// Post launches the app in the background to post n, without waiting.
func (a *App) Post(n Notification) error {
	start := a.start
	if start == nil {
		start = func(name string, args ...string) error {
			//nolint:gosec // running programs with variable arguments is this tool's purpose
			cmd := exec.CommandContext(context.Background(), name, args...)
			if err := cmd.Start(); err != nil {
				return fmt.Errorf("start %s: %w", name, err)
			}
			go cmd.Wait() //nolint:errcheck // only reaps the child; its exit status doesn't matter
			return nil
		}
	}
	return start("open", "-g", "-n", a.Path, "--args", "post", n.Title, n.Subtitle, n.Body, a.Log)
}

// Test asks the app whether notifications are allowed (the first time, macOS
// asks the owner).
func (a *App) Test() error {
	check := a.check
	if check == nil {
		check = a.runCheck
	}
	out, err := check()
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

func (a *App) runCheck() (string, error) {
	// open --stdout doesn't write into a file that already exists: give it a new path
	dir, err := os.MkdirTemp("", "blueslip-check-")
	if err != nil {
		return "", fmt.Errorf("make temp dir: %w", err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck // best-effort cleanup of a temp dir
	out := filepath.Join(dir, "out")
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	//nolint:gosec // a.Path is the app bundle this notifier was configured with
	cmd := exec.CommandContext(ctx, "open", "-W", "-n", "--stdout", out, a.Path, "--args", "check")
	if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	b, err := os.ReadFile(out) //nolint:gosec // out is inside the temp dir made above
	if err != nil {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return string(b), nil
}
