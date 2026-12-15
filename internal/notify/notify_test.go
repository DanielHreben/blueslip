package notify

import (
	"strings"
	"testing"
)

const (
	agentApp  = "claude"
	testKey   = "work-key"
	testTitle = testKey + " → server"
)

func TestNoticeLayout(t *testing.T) {
	n := Notice(&Request{
		Key: testKey, Target: "server", App: agentApp, Folder: "/Users/me/code/site/.claude/worktrees/fix-login-1a2b3c",
		Command: "ssh server journalctl -u backup", Reason: "Count the failed backups",
	})
	if n.Title != testTitle {
		t.Errorf("title %q", n.Title)
	}
	if n.Subtitle != "claude · site/fix-login-1a2b3c" {
		t.Errorf("subtitle %q", n.Subtitle)
	}
	if n.Body != "Count the failed backups\nssh server journalctl -u backup" {
		t.Errorf("body %q", n.Body)
	}
}

func TestNoticeNoReasonAndLongCommand(t *testing.T) {
	n := Notice(&Request{
		Key: testKey, Target: "github.com", App: "node", Folder: "/r/webapp",
		Command: "ssh " + strings.Repeat("x", 300),
	})
	if !strings.HasPrefix(n.Body, "(no slip lodged)\nssh ") || len([]rune(n.Body)) > 17+1+120 {
		t.Errorf("body %q (%d)", n.Body, len([]rune(n.Body)))
	}
	if n.Subtitle != "node · webapp" {
		t.Errorf("subtitle %q", n.Subtitle)
	}
}

func TestNoticeCommandLimit(t *testing.T) {
	fits := strings.Repeat("é", 120)
	if n := Notice(&Request{Key: testKey, Command: fits, Reason: "r"}); n.Body != "r\n"+fits {
		t.Errorf("120 runes: body %q", n.Body)
	}
	long := strings.Repeat("é", 121)
	if n := Notice(&Request{Key: testKey, Command: long, Reason: "r"}); n.Body != "r\n"+long[:2*119]+"…" {
		t.Errorf("121 runes: body %q", n.Body)
	}
}

func TestNoticeSigning(t *testing.T) {
	n := Notice(&Request{
		Key: testKey, Signing: true, App: agentApp, Folder: "/Users/me/code/site",
		Command: "git commit -m x", Reason: "r",
	})
	if n.Title != "work-key → commit signature" {
		t.Errorf("title %q", n.Title)
	}
}

func TestShortFolder(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/me/code/site":                        "site",
		"/Users/me/code/infra/.claude/worktrees/abc": "infra/abc",
		"/": "/",
		"":  "",
	} {
		if got := ShortFolder(in); got != want {
			t.Errorf("%q: %q want %q", in, got, want)
		}
	}
}

func TestNoticeNamesTheAgent(t *testing.T) {
	n := Notice(&Request{Key: "work-key", Target: "server", App: agentApp, Folder: "/x/webapp", Agent: "bitwarden"})
	if n.Subtitle != "claude · webapp · bitwarden" {
		t.Errorf("subtitle %q", n.Subtitle)
	}
}

func TestNoneAndOpen(t *testing.T) {
	n, err := Open(NoneName, Options{})
	if err != nil || n.Name() != NoneName || n.Post(Notification{}) != nil {
		t.Fatalf("none: %v %v", n, err)
	}
	if changes, err := n.Setup(); changes != nil || err != nil || n.Remove() != nil {
		t.Fatalf("setup: %v %v", changes, err)
	}
	if cs := n.Checks(); len(cs) != 1 || !cs[0].OK {
		t.Fatalf("checks: %+v", cs)
	}
}

func TestOpenUnknown(t *testing.T) {
	if _, err := Open("pigeon", Options{}); err == nil || !strings.Contains(err.Error(), "none") {
		t.Fatalf("unknown: %v", err)
	}
}
