package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaults(t *testing.T) {
	d := Defaults()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"Mode", d.Mode, LogOnly},
		{"Backend", d.Backend, "bitwarden"},
		{"BitwardenSocket", d.BitwardenSocket, filepath.Join(
			home, "Library", "Containers", "com.bitwarden.desktop", "Data", ".bitwarden-ssh-agent.sock",
		)},
		{"RealSSH", d.RealSSH, ""},
		{"RealSSHKeygen", d.RealSSHKeygen, ""},
		{"ReasonTTL", d.ReasonTTL, 2 * time.Minute},
		{"ApprovalLimit", d.ApprovalLimit, 2 * time.Minute},
		{"EscalationWindow", d.EscalationWindow, 10 * time.Minute},
		{"EscalationThreshold", d.EscalationThreshold, 3},
		{"AgentApps", strings.Join(d.AgentApps, ","), "claude,Claude,codex,opencode,vibe"},
		{"TerminalApps", strings.Join(d.TerminalApps, ","), "Terminal,iTerm2,ghostty,WezTerm,kitty,Alacritty"},
		{"HookPatterns", strings.Join(d.HookPatterns, " "), `\bgit\s+(push|commit|fetch|pull)\b \bssh\b \brsync\b`},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestLoadMissingIsDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != LogOnly || c.ApprovalLimit != 2*time.Minute {
		t.Errorf("got %+v", c)
	}
}

func TestLoadOverlay(t *testing.T) {
	c, err := Load(writeFile(t, "mode = \"enforce\"\napproval_limit = \"30s\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Mode, want.ApprovalLimit = Enforce, 30*time.Second
	if c.Mode != want.Mode || c.ApprovalLimit != want.ApprovalLimit || c.ReasonTTL != want.ReasonTTL ||
		c.BitwardenSocket != want.BitwardenSocket || len(c.AgentApps) != len(want.AgentApps) {
		t.Errorf("got %+v", c)
	}
}

const badTOML = "bad toml"

func TestLoadInvalidIsError(t *testing.T) {
	cases := map[string]string{
		badTOML:          "mode = ",
		"mode":           "mode = \"sometimes\"",
		"approval_limit": "approval_limit = \"soon\"",
		"surprise":       "surprise = 1",
	}
	for key, body := range cases {
		_, err := Load(writeFile(t, body))
		if err == nil {
			t.Errorf("%s: no error", key)
			continue
		}
		if key != badTOML && !strings.Contains(err.Error(), key) {
			t.Errorf("%s: error %q doesn't name the key", key, err)
		}
	}
}

func TestDefaultPaths(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin paths")
	}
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

func TestLoadNotifier(t *testing.T) {
	if Defaults().Notifier != "macos" {
		t.Errorf("default notifier %q", Defaults().Notifier)
	}
	c, err := Load(writeFile(t, "notifier = \"none\"\n"))
	if err != nil || c.Notifier != "none" {
		t.Fatalf("got %q, %v", c.Notifier, err)
	}
	if _, err := Load(writeFile(t, "notifier = \"pigeon\"\n")); err == nil || !strings.Contains(err.Error(), "notifier") {
		t.Errorf("bad notifier: %v", err)
	}
}

func TestLoadInvalidFailsClosed(t *testing.T) {
	for name, body := range map[string]string{
		"typo next to enforce": "mode = \"enforce\"\napproval_limits = \"30s\"\n",
		badTOML:                "mode = \"log-only\"\nthis is not toml\n",
		"bad mode":             "mode = \"sometimes\"\n",
	} {
		c, err := Load(writeFile(t, body))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if c.Mode != Enforce {
			t.Errorf("%s: mode %s, want enforce (fail closed)", name, c.Mode)
		}
	}
}
