// Package setup holds what doctor and install share with the parts of Blue Slip
// that bring their own checks and changes: notifiers, stores and agent
// integrations (decisions 0031, 0035, 0043).
package setup

// Check is one line of doctor's report.
type Check struct {
	Name     string
	OK       bool
	Detail   string
	Fix      string // what to do, when it isn't OK
	WarnOnly bool   // a problem that doesn't fail doctor
}

// Change is one change install makes, shown to the owner before it's made.
type Change struct {
	// Describe says what will change, worded for the owner.
	Describe string
	// Apply makes the change and returns what uninstall needs to undo it.
	Apply func() (Record, error)
}

// Record is one change install made, kept so uninstall can undo it (decision 0036).
type Record struct {
	// Kind says what changed: KindLink, KindGit, KindNotifier or KindHook.
	Kind string `json:"kind"`
	// Target is what changed: a link's path, a git setting's key, or the
	// notifier's or agent integration's name.
	Target string `json:"target"`
	// Value is what install set: a link's destination, a git setting's value,
	// or the file a notifier or hook wrote.
	Value string `json:"value,omitempty"`
	// Previous is a git setting's value before install, if it had one.
	Previous *string `json:"previous,omitempty"`
}

// The kinds of record.
const (
	KindLink     = "link"
	KindGit      = "git"
	KindNotifier = "notifier"
	KindHook     = "hook"
)
