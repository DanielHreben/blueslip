package gate

import (
	"strings"
	"testing"
	"time"
)

const (
	github  = "github.com"
	workKey = "work-key"
	broken  = "config broken"
)

func TestExitCodes(t *testing.T) {
	own := map[Outcome]int{NoReason: 80, RefusedOrLocked: 81, TimedOut: 82, SetupError: 83, Escalated: 84}
	for o, want := range own {
		got, ok := ExitCode(o)
		if !ok || got != want {
			t.Errorf("%s: %d,%v want %d,true", o, got, ok, want)
		}
	}
	for _, o := range []Outcome{Approved, Reused, NotGated, NoPrompt, WouldRefuse, Bypassed, SetupErrorAllowed, Failed} {
		if _, ok := ExitCode(o); ok {
			t.Errorf("%s should use the program's exit code", o)
		}
	}
}

func TestMessages(t *testing.T) {
	a := MsgArgs{Key: workKey, Target: github, Fault: broken, Limit: 2 * time.Minute}
	want := map[Outcome][]string{
		NoReason: {
			"no slip lodged", "not a fault", workKey, github,
			"blueslip lodge \"<why>\" --key work-key --to github.com",
		},
		RefusedOrLocked: {"Don't retry", "stop"},
		TimedOut:        {"Don't retry", "2m0s"},
		SetupError:      {broken, "blueslip doctor"},
		Escalated:       {"Stop and ask"},
	}
	for o, parts := range want {
		m := Message(o, a)
		if !strings.HasPrefix(m, "blueslip: ") {
			t.Errorf("%s: %q lacks prefix", o, m)
		}
		for _, p := range parts {
			if !strings.Contains(m, p) {
				t.Errorf("%s: %q lacks %q", o, m, p)
			}
		}
	}
	for _, o := range []Outcome{Approved, Reused, NotGated, NoPrompt, WouldRefuse, Bypassed, Failed} {
		if m := Message(o, a); m != "" {
			t.Errorf("%s: unexpected message %q", o, m)
		}
	}
}

func TestNoReasonRetryLine(t *testing.T) {
	for _, c := range []struct {
		a          MsgArgs
		lead, line string
	}{
		{
			MsgArgs{Key: workKey, Target: github},
			"no slip lodged for work-key → github.com.",
			`blueslip lodge "<why>" --key work-key --to github.com`,
		},
		{MsgArgs{Target: github}, "no slip lodged for github.com.", `blueslip lodge "<why>" --to github.com`},
		{MsgArgs{Key: workKey}, "no slip lodged for work-key.", `blueslip lodge "<why>" --key work-key`},
		{
			MsgArgs{Key: "Work key", Target: "/Users/me/Mobile Documents/repo"},
			"no slip lodged for Work key → /Users/me/Mobile Documents/repo.",
			`blueslip lodge "<why>" --key 'Work key' --to '/Users/me/Mobile Documents/repo'`,
		},
		{
			MsgArgs{Key: "it's", Target: github},
			"no slip lodged for it's → github.com.",
			`blueslip lodge "<why>" --key 'it'\''s' --to github.com`,
		},
	} {
		m := Message(NoReason, c.a)
		if !strings.Contains(m, c.lead) || !strings.HasSuffix(m, c.line) {
			t.Errorf("%+v: %q", c.a, m)
		}
		if strings.Contains(m, "  ") {
			t.Errorf("%+v: double space in %q", c.a, m)
		}
	}
}

func TestOtherOutcomes(t *testing.T) {
	a := MsgArgs{Fault: broken}
	if m := Message(SetupErrorAllowed, a); !strings.Contains(m, broken) || !strings.Contains(m, "log-only") {
		t.Errorf("setup error allowed: %q", m)
	}
	if _, ok := ExitCode(Interrupted); ok {
		t.Error("interrupted should use the program's exit code")
	}
	if m := Message(Interrupted, a); m != "" {
		t.Errorf("interrupted: unexpected message %q", m)
	}
	unknown := Outcome("unknown")
	if code, ok := ExitCode(unknown); ok || code != 0 {
		t.Errorf("unknown outcome: %d,%v", code, ok)
	}
	if m := Message(unknown, a); m != "" {
		t.Errorf("unknown outcome: unexpected message %q", m)
	}
}

func TestQuoteArgEdges(t *testing.T) {
	for _, s := range []string{"a", "z", "A", "Z", "0", "9", "az-AZ_09@%+=:,./"} {
		if got := quoteArg(s); got != s {
			t.Errorf("%q: got %q, want it plain", s, got)
		}
	}
	for _, s := range []string{"`", "{", "[", "a b", "$x", "~"} {
		if got, want := quoteArg(s), "'"+s+"'"; got != want {
			t.Errorf("%q: got %q, want %q", s, got, want)
		}
	}
}
