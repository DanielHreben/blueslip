package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/notify"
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
	checks := []struct {
		name      string
		got, want any
	}{
		{"Mode", d.Mode, LogOnly},
		{"KeyAgents", len(d.KeyAgents), 1},
		{"KeyAgents[0]", d.KeyAgents[0], KeyAgent{Backend: bitwardenName}},
		{"RealSSH", d.RealSSH, ""},
		{"RealSSHKeygen", d.RealSSHKeygen, ""},
		{"ReasonTTL", d.ReasonTTL, 2 * time.Minute},
		{"ReasonTTLMax", d.ReasonTTLMax, 10 * time.Minute},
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
		len(c.KeyAgents) != 1 || len(c.AgentApps) != len(want.AgentApps) {
		t.Errorf("got %+v", c)
	}
}

const (
	badTOML       = "bad toml"
	bitwardenName = "bitwarden"
)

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

func TestLoadNotifier(t *testing.T) {
	if Defaults().Notifier != notify.Default {
		t.Errorf("default notifier %q", Defaults().Notifier)
	}
	c, err := Load(writeFile(t, "notifier = \"none\"\n"))
	if err != nil || c.Notifier != "none" {
		t.Fatalf("got %q, %v", c.Notifier, err)
	}
	for _, bad := range []string{"pigeon", "macos"} { // macos was the app-or-osascript notifier before 0031
		c, err := Load(writeFile(t, "notifier = \""+bad+"\"\n"))
		if err == nil || !strings.Contains(err.Error(), "notifier") || c.Mode != Enforce {
			t.Errorf("%s: %v, mode %s", bad, err, c.Mode)
		}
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

func TestLoadKeyAgents(t *testing.T) {
	c, err := Load(writeFile(t, `
[[key_agent]]
backend = "bitwarden"

[[key_agent]]
backend = "bitwarden"
socket = "~/agents/second.sock"
`))
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(home, "agents", "second.sock")
	want := []KeyAgent{{Backend: bitwardenName}, {Backend: bitwardenName, Socket: second}}
	if len(c.KeyAgents) != len(want) || c.KeyAgents[0] != want[0] || c.KeyAgents[1] != want[1] {
		t.Fatalf("got %+v", c.KeyAgents)
	}
}

func TestLoadKeyAgentsInvalid(t *testing.T) {
	for name, body := range map[string]string{
		"unknown backend": "[[key_agent]]\nbackend = \"pigeon\"\n",
		"empty list":      "key_agent = []\n",
		"old backend":     "backend = \"bitwarden\"\n",
		"old socket":      "bitwarden_socket = \"/tmp/a.sock\"\n",
	} {
		c, err := Load(writeFile(t, body))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if c.Mode != Enforce {
			t.Errorf("%s: mode %s, want enforce", name, c.Mode)
		}
	}
}

func TestLoadOtherSettings(t *testing.T) {
	c, err := Load(writeFile(t, `
real_ssh = "~/bin/ssh"
real_ssh_keygen = "/usr/bin/ssh-keygen"
reason_ttl = "1m"
escalation_window = "5m"
escalation_threshold = 5
agent_apps = ["myagent"]
terminal_apps = ["myterm"]
hook_patterns = ["\\bdeploy\\b"]
`))
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"real_ssh", c.RealSSH, filepath.Join(home, "bin", "ssh")},
		{"real_ssh_keygen", c.RealSSHKeygen, "/usr/bin/ssh-keygen"},
		{"reason_ttl", c.ReasonTTL, time.Minute},
		{"escalation_window", c.EscalationWindow, 5 * time.Minute},
		{"escalation_threshold", c.EscalationThreshold, 5},
		{"agent_apps", strings.Join(c.AgentApps, ","), "myagent"},
		{"terminal_apps", strings.Join(c.TerminalApps, ","), "myterm"},
		{"hook_patterns", strings.Join(c.HookPatterns, ","), `\bdeploy\b`},
	}
	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("%s = %v, want %v", ch.name, ch.got, ch.want)
		}
	}
}

func TestLoadBadThresholdAndDurations(t *testing.T) {
	for name, body := range map[string]string{
		"threshold":    "escalation_threshold = 0\n",
		"negative ttl": "reason_ttl = \"-1m\"\n",
		"zero window":  "escalation_window = \"0s\"\n",
		"unreadable":   "mode = 1\n",
	} {
		if _, err := Load(writeFile(t, body)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLoadThresholdOfOne(t *testing.T) {
	c, err := Load(writeFile(t, "escalation_threshold = 1\n"))
	if err != nil || c.EscalationThreshold != 1 {
		t.Fatalf("threshold 1: %d, %v", c.EscalationThreshold, err)
	}
}

func TestExpand(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"~": home, "~/x": filepath.Join(home, "x"), "/abs": "/abs", "rel": "rel"} {
		if got := expand(in); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHomeWithoutHOME(t *testing.T) {
	t.Setenv("HOME", "")
	if got := home(); got != "/" {
		t.Errorf("home() = %q, want /", got)
	}
}

func TestReasonTTLIsCappedByMax(t *testing.T) {
	c, err := Load(writeFile(t, "reason_ttl = \"30m\"\n"))
	if err != nil || c.ReasonTTL != 10*time.Minute {
		t.Fatalf("default cap: %s, %v", c.ReasonTTL, err)
	}
	c, err = Load(writeFile(t, "reason_ttl = \"30m\"\nreason_ttl_max = \"1h\"\n"))
	if err != nil || c.ReasonTTL != 30*time.Minute || c.ReasonTTLMax != time.Hour {
		t.Fatalf("raised cap: %s %s, %v", c.ReasonTTL, c.ReasonTTLMax, err)
	}
	c, err = Load(writeFile(t, "reason_ttl_max = \"1m\"\n"))
	if err != nil || c.ReasonTTL != time.Minute {
		t.Fatalf("lowered cap: %s, %v", c.ReasonTTL, err)
	}
}
