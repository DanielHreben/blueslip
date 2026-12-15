// Package notify shows the owner who is asking for a key, and why.
package notify

import (
	"path/filepath"
	"strings"
)

// Notification is what a notifier shows.
type Notification struct {
	Title, Subtitle, Body string
}

// Notifier posts notices.
type Notifier interface {
	Post(n Notification) error
	Test() error
}

// Request describes the key request a notice is about.
type Request struct {
	Key, Target, App, Folder, Command, Reason string
	// Agent names the key agent when more than one is guarded (decision 0040).
	Agent   string
	Signing bool
}

const (
	maxCommand = 120
	splitParts = 2 // the first path element and the rest
)

// Notice lays a request out: the key and where it goes, then who asks from
// where, then why and the command.
func Notice(r *Request) Notification {
	target := r.Target
	if r.Signing {
		target = "commit signature"
	}
	title := r.Key
	if target != "" {
		title += " → " + target
	}
	reason := r.Reason
	if reason == "" {
		reason = "(no slip lodged)"
	}
	cmd := r.Command
	if c := []rune(cmd); len(c) > maxCommand {
		cmd = string(c[:maxCommand-1]) + "…"
	}
	subtitle := r.App + " · " + ShortFolder(r.Folder)
	if r.Agent != "" {
		subtitle += " · " + r.Agent
	}
	return Notification{Title: title, Subtitle: subtitle, Body: reason + "\n" + cmd}
}

// ShortFolder is the folder's name, with the repo in front for a worktree
// under <repo>/.claude/worktrees/.
func ShortFolder(p string) string {
	if p == "" || p == "/" {
		return p
	}
	const wt = "/.claude/worktrees/"
	if before, after, ok := strings.Cut(p, wt); ok {
		return filepath.Base(before) + "/" + strings.SplitN(after, "/", splitParts)[0]
	}
	return filepath.Base(p)
}

type none struct{}

// NewNone returns a notifier that posts nothing (tests, headless machines).
func NewNone() Notifier { return none{} }

func (none) Post(Notification) error { return nil }
func (none) Test() error             { return nil }
