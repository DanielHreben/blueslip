// Package procinfo finds out who started a request: the ancestor processes,
// and whether a terminal is attached.
package procinfo

import (
	"errors"
	"path/filepath"
	"slices"
)

// ErrUnsupported is returned on platforms without an implementation.
var ErrUnsupported = errors.New("process info is not supported on this platform yet")

// Proc is one process in the chain.
type Proc struct {
	PID  int
	Name string
	Args []string
}

// Info reads process details.
type Info interface {
	// Ancestors returns pid itself, then its parent, and so on up to pid 1.
	Ancestors(pid int) ([]Proc, error)
	// HasTTY reports whether this process has a controlling terminal.
	HasTTY() bool
}

func names(p Proc) []string {
	n := []string{p.Name}
	if len(p.Args) > 0 {
		n = append(n, filepath.Base(p.Args[0]))
	}
	return n
}

func matches(p Proc, list []string) (string, bool) {
	for _, n := range names(p) {
		if slices.Contains(list, n) {
			return n, true
		}
	}
	return "", false
}

// Classify names the app behind a request (nearest known ancestor) and
// whether it is the owner typing in a terminal.
func Classify(anc []Proc, hasTTY bool, agentApps, terminalApps []string) (app string, ownerTerminal bool) {
	app = "unknown"
	var sawTerm, sawAgent bool
	for _, p := range anc {
		if n, ok := matches(p, agentApps); ok {
			if !sawAgent && !sawTerm {
				app = n
			}
			sawAgent = true
		} else if n, ok := matches(p, terminalApps); ok {
			if !sawAgent && !sawTerm {
				app = n
			}
			sawTerm = true
		}
	}
	return app, hasTTY && sawTerm && !sawAgent
}
