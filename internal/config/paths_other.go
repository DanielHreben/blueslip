//go:build !darwin

package config

import "path/filepath"

// platformPaths is the XDG layout.
func platformPaths(home string, getenv func(string) string) Paths {
	xdg := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return filepath.Join(home, def)
	}
	return Paths{
		Config:  filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "blueslip", "config.toml"),
		DataDir: filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "blueslip"),
		Log:     filepath.Join(xdg("XDG_STATE_HOME", ".local/state"), "blueslip", "requests.jsonl"),
	}
}
