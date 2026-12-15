// Package store keeps reason records and the request log.
package store

import (
	"fmt"
	"time"

	"github.com/DanielHreben/blueslip/internal/setup"
)

// Reason is a reason an agent recorded before a request.
type Reason struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
	Text    string    `json:"text"`
	Key     string    `json:"key,omitempty"`
	Target  string    `json:"target,omitempty"`
	Folder  string    `json:"folder"`
	App     string    `json:"app,omitempty"`
}

// Entry is one line of the request log.
type Entry struct {
	Time        time.Time `json:"time"`
	ID          string    `json:"id"`
	Mode        string    `json:"mode"`
	Op          string    `json:"op"`
	Target      string    `json:"target,omitempty"`
	Key         string    `json:"key,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Backend     string    `json:"backend,omitempty"`
	Socket      string    `json:"socket,omitempty"`
	App         string    `json:"app,omitempty"`
	Ancestors   []string  `json:"ancestors,omitempty"`
	Folder      string    `json:"folder,omitempty"`
	Command     string    `json:"command,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	ReasonID    string    `json:"reason_id,omitempty"`
	WaitMS      int64     `json:"wait_ms"`
	Outcome     string    `json:"outcome"`
	Exit        int       `json:"exit"`
	Version     string    `json:"version,omitempty"`
}

// Store is where reasons and log entries live.
type Store interface {
	PutReason(r Reason) error
	// MatchReason returns the newest unexpired reason for folder whose key and
	// target (where set) match, or nil.
	MatchReason(folder, key, target string, now time.Time) (*Reason, error)
	Append(e Entry) error
	Entries(since time.Time) ([]Entry, error)
	// Show shows the log to the owner, however suits the store (decision 0043).
	Show() error
	// Checks are doctor's checks, each with its own fix.
	Checks() []setup.Check
}

// Options is where a store may keep its data.
type Options struct {
	Reasons string // a folder for slips
	Log     string // the request log's path
}

// Kind is one way of storing slips and the log.
type Kind struct {
	Name string
	New  func(o Options) (Store, error)
}

// Default is the store used: the only one so far, so there's no setting for it yet.
const Default = FilesName

// Kinds lists the stores available.
func Kinds() []Kind {
	return []Kind{{Name: FilesName, New: func(o Options) (Store, error) { return NewFiles(o.Reasons, o.Log) }}}
}

// Open builds the store called name.
func Open(name string, o Options) (Store, error) {
	for _, k := range Kinds() {
		if k.Name == name {
			return k.New(o)
		}
	}
	return nil, fmt.Errorf("unknown store %q", name)
}
