// Package integration holds Blue Slip's integrations with coding agents
// (decision 0035). Each one finds its agent, reads the agent's hook calls, and
// installs, removes and checks its hook in the agent's settings. install,
// uninstall, doctor and the hook command know only the interface.
package integration

import (
	"io"

	"github.com/DanielHreben/blueslip/internal/setup"
)

// Integration is one coding agent's integration.
type Integration interface {
	// Name is the integration's name, as in `blueslip hook <name>`.
	Name() string
	// App is the agent's name, recorded on the slips its hook lodges.
	App() string
	// Found reports whether the agent is installed on this machine.
	Found() bool
	// ParseHook reads one hook call. Its Command is empty when the call
	// isn't about running a shell command.
	ParseHook(in io.Reader) (Call, error)
	// Install is what installs the hook: none when it's installed. An error
	// means it can't be installed safely; it says what to add by hand.
	Install() ([]setup.Change, error)
	// Remove is what removes the hook: none when there's no hook. An error
	// means it can't be removed safely; it says what to remove by hand.
	Remove() ([]setup.Change, error)
	// Check is doctor's line about the hook.
	Check() setup.Check
}

// Call is what an agent is about to run.
type Call struct {
	Command     string // the shell command
	Description string // the agent's own words about it, if any
	Dir         string // the folder it runs in, if known
}

// Options is what an integration needs to know about this install.
type Options struct {
	Home     string // the owner's home folder
	Blueslip string // the blueslip a hook runs
}

// All lists every integration.
func All(o Options) []Integration { return []Integration{newClaudeCode(o)} }

// Lookup finds the integration called name.
func Lookup(name string, o Options) (Integration, bool) {
	for _, i := range All(o) {
		if i.Name() == name {
			return i, true
		}
	}
	return nil, false
}
