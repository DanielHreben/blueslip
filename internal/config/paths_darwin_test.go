//go:build darwin

package config

import (
	"strings"
	"testing"
)

func TestDefaultPaths(t *testing.T) {
	p := DefaultPaths()
	ends := map[string]string{
		p.Config:  ".config/blueslip/config.toml",
		p.DataDir: "Library/Application Support/blueslip",
		p.Reasons: "Library/Application Support/blueslip/reasons",
		p.Marks:   "Library/Application Support/blueslip/marks",
		p.Log:     "Library/Logs/blueslip/requests.jsonl",
	}
	for got, want := range ends {
		if !strings.HasSuffix(got, want) {
			t.Errorf("%q doesn't end with %q", got, want)
		}
	}
}
