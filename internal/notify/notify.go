// Package notify shows the owner who is asking for a key, and why.
package notify

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/setup"
)

// Notification is what a notifier shows.
type Notification struct {
	Title, Subtitle, Body string
}

// Notifier is everything about one way of showing notices (decision 0031):
// posting, what install has to set up, and doctor's checks, which include
// testing that notices get through. Each stands alone: there's no fallback
// from one to another.
type Notifier interface {
	Name() string
	// Post shows n without waiting for the owner.
	Post(n Notification) error
	// Setup is what install should change for notices to work; none when
	// they already do. An error means install can't set it up.
	Setup() ([]setup.Change, error)
	// Remove is what uninstall should change to take away what Setup made;
	// none when there's nothing of Blue Slip's left.
	Remove() []setup.Change
	// Checks are doctor's checks, each with its own fix.
	Checks() []setup.Check
}

// Options is what a notifier may need to know about this install.
type Options struct {
	Home     string // the owner's home folder
	Self     string // this binary's resolved path; blueslip-notify is installed next to it
	Blueslip string // the path a notice runs to show the log: blueslip log --show
	Version  string // blueslip's version
}

// Kind is one notifier this platform offers.
type Kind struct {
	Name string
	New  func(o Options) Notifier
}

// Names lists the notifiers this platform offers.
func Names() []string {
	names := make([]string, 0, len(Kinds()))
	for _, k := range Kinds() {
		names = append(names, k.Name)
	}
	return names
}

// Open builds the notifier called name.
func Open(name string, o Options) (Notifier, error) {
	for _, k := range Kinds() {
		if k.Name == name {
			return k.New(o), nil
		}
	}
	return nil, fmt.Errorf("unknown notifier %q: this platform has %s", name, strings.Join(Names(), ", "))
}

// noticesCheck is the name of doctor's check that notices get through.
const noticesCheck = "notices"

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

// None posts nothing: for machines without a notifier, and for tests.
type None struct{}

// Name is "none".
func (None) Name() string { return NoneName }

// Post does nothing.
func (None) Post(Notification) error { return nil }

// Setup needs nothing.
func (None) Setup() ([]setup.Change, error) { return nil, nil }

// Remove has nothing to take away.
func (None) Remove() []setup.Change { return nil }

// Checks reports that requests come without a notice.
func (None) Checks() []setup.Check {
	return []setup.Check{{Name: noticesCheck, OK: true, Detail: "none: prompts come without a notice"}}
}

// NoneName is the notifier that shows nothing.
const NoneName = "none"

func noneKind() Kind { return Kind{Name: NoneName, New: func(Options) Notifier { return None{} }} }
