// Package config loads Blue Slip's settings and knows where its files live.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Mode says whether requests without a reason are refused.
type Mode string

const (
	// LogOnly records requests without a reason but lets them through.
	LogOnly Mode = "log-only"
	// Enforce refuses requests without a reason.
	Enforce Mode = "enforce"
)

const (
	defaultReasonTTL           = 2 * time.Minute
	defaultApprovalLimit       = 2 * time.Minute
	defaultEscalationWindow    = 10 * time.Minute
	defaultEscalationThreshold = 3
)

// Config holds every setting; Defaults gives the built-in values.
type Config struct {
	Mode                Mode
	Backend             string
	Notifier            string // "macos" or "none"
	BitwardenSocket     string
	RealSSH             string // empty: the first ssh on PATH that isn't blueslip
	RealSSHKeygen       string // empty: the first ssh-keygen on PATH that isn't blueslip
	ReasonTTL           time.Duration
	ApprovalLimit       time.Duration
	EscalationWindow    time.Duration
	EscalationThreshold int
	AgentApps           []string
	TerminalApps        []string
	HookPatterns        []string
}

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return h
}

// Defaults returns the built-in settings.
func Defaults() Config {
	return Config{
		Mode:     LogOnly,
		Backend:  "bitwarden",
		Notifier: "macos",
		BitwardenSocket: filepath.Join(
			home(), "Library", "Containers", "com.bitwarden.desktop", "Data", ".bitwarden-ssh-agent.sock",
		),
		ReasonTTL:           defaultReasonTTL,
		ApprovalLimit:       defaultApprovalLimit,
		EscalationWindow:    defaultEscalationWindow,
		EscalationThreshold: defaultEscalationThreshold,
		AgentApps:           []string{"claude", "Claude", "codex", "opencode", "vibe"},
		TerminalApps:        []string{"Terminal", "iTerm2", "ghostty", "WezTerm", "kitty", "Alacritty"},
		HookPatterns:        []string{`\bgit\s+(push|commit|fetch|pull)\b`, `\bssh\b`, `\brsync\b`},
	}
}

type fileConfig struct {
	Mode                *string   `toml:"mode"`
	Backend             *string   `toml:"backend"`
	Notifier            *string   `toml:"notifier"`
	BitwardenSocket     *string   `toml:"bitwarden_socket"`
	RealSSH             *string   `toml:"real_ssh"`
	RealSSHKeygen       *string   `toml:"real_ssh_keygen"`
	ReasonTTL           *string   `toml:"reason_ttl"`
	ApprovalLimit       *string   `toml:"approval_limit"`
	EscalationWindow    *string   `toml:"escalation_window"`
	EscalationThreshold *int      `toml:"escalation_threshold"`
	AgentApps           *[]string `toml:"agent_apps"`
	TerminalApps        *[]string `toml:"terminal_apps"`
	HookPatterns        *[]string `toml:"hook_patterns"`
}

func expand(p string) string {
	if p == "~" {
		return home()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home(), p[2:])
	}
	return p
}

// Load reads path over the defaults. A missing file gives the defaults. An
// invalid file fails closed: the error comes back with Mode set to Enforce.
func Load(path string) (Config, error) {
	c, err := loadFile(path)
	if err != nil {
		c.Mode = Enforce
	}
	return c, err
}

func loadFile(path string) (Config, error) {
	c := Defaults()
	var f fileConfig
	md, err := toml.DecodeFile(path, &f)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		return c, fmt.Errorf("config %s: unknown setting %s", path, und[0])
	}
	if err := f.apply(&c, path); err != nil {
		return c, err
	}
	return c, nil
}

// apply lays the settings found in the file over c.
func (f *fileConfig) apply(c *Config, path string) error {
	if err := f.applyChoices(c, path); err != nil {
		return err
	}
	str := func(dst, v *string) {
		if v != nil {
			*dst = expand(*v)
		}
	}
	str(&c.Backend, f.Backend)
	str(&c.BitwardenSocket, f.BitwardenSocket)
	str(&c.RealSSH, f.RealSSH)
	str(&c.RealSSHKeygen, f.RealSSHKeygen)
	if err := f.applyDurations(c, path); err != nil {
		return err
	}
	if f.EscalationThreshold != nil {
		if *f.EscalationThreshold < 1 {
			return fmt.Errorf("config %s: escalation_threshold must be at least 1", path)
		}
		c.EscalationThreshold = *f.EscalationThreshold
	}
	if f.AgentApps != nil {
		c.AgentApps = *f.AgentApps
	}
	if f.TerminalApps != nil {
		c.TerminalApps = *f.TerminalApps
	}
	if f.HookPatterns != nil {
		c.HookPatterns = *f.HookPatterns
	}
	return nil
}

// applyChoices sets the settings that take one of a few fixed values.
func (f *fileConfig) applyChoices(c *Config, path string) error {
	if f.Mode != nil {
		switch Mode(*f.Mode) {
		case LogOnly, Enforce:
			c.Mode = Mode(*f.Mode)
		default:
			return fmt.Errorf("config %s: mode %q is not log-only or enforce", path, *f.Mode)
		}
	}
	if f.Notifier != nil {
		if *f.Notifier != "macos" && *f.Notifier != "none" {
			return fmt.Errorf("config %s: notifier %q is not macos or none", path, *f.Notifier)
		}
		c.Notifier = *f.Notifier
	}
	return nil
}

// applyDurations sets the settings written as durations like "2m".
func (f *fileConfig) applyDurations(c *Config, path string) error {
	for _, d := range []struct {
		key string
		dst *time.Duration
		v   *string
	}{
		{"reason_ttl", &c.ReasonTTL, f.ReasonTTL},
		{"approval_limit", &c.ApprovalLimit, f.ApprovalLimit},
		{"escalation_window", &c.EscalationWindow, f.EscalationWindow},
	} {
		if d.v == nil {
			continue
		}
		v, err := time.ParseDuration(*d.v)
		if err != nil || v <= 0 {
			return fmt.Errorf("config %s: %s %q is not a positive duration like \"2m\"", path, d.key, *d.v)
		}
		*d.dst = v
	}
	return nil
}

// Paths are where blueslip keeps its files.
type Paths struct {
	Config, DataDir, Reasons, Marks, Log string
}

// DefaultPaths returns the platform's paths (macOS layout on darwin, XDG elsewhere).
func DefaultPaths() Paths {
	h := home()
	var p Paths
	if runtime.GOOS == "darwin" {
		p = Paths{
			Config:  filepath.Join(h, ".config", "blueslip", "config.toml"),
			DataDir: filepath.Join(h, "Library", "Application Support", "blueslip"),
			Log:     filepath.Join(h, "Library", "Logs", "blueslip", "requests.jsonl"),
		}
	} else {
		xdg := func(env, def string) string {
			if v := os.Getenv(env); v != "" {
				return v
			}
			return filepath.Join(h, def)
		}
		p = Paths{
			Config:  filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "blueslip", "config.toml"),
			DataDir: filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "blueslip"),
			Log:     filepath.Join(xdg("XDG_STATE_HOME", ".local/state"), "blueslip", "requests.jsonl"),
		}
	}
	p.Reasons = filepath.Join(p.DataDir, "reasons")
	p.Marks = filepath.Join(p.DataDir, "marks")
	return p
}
