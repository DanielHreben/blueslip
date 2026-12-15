//go:build darwin

package config

import "path/filepath"

// platformPaths is the macOS layout: the config with other dotfiles, data and
// the log in the Library folders. getenv is unused here.
func platformPaths(home string, _ func(string) string) Paths {
	return Paths{
		Config:  filepath.Join(home, ".config", "blueslip", "config.toml"),
		DataDir: filepath.Join(home, "Library", "Application Support", "blueslip"),
		Log:     filepath.Join(home, "Library", "Logs", "blueslip", "requests.jsonl"),
	}
}
