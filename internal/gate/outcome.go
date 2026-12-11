// Package gate decides what happens to a request and how it is reported.
package gate

import (
	"fmt"
	"strings"
	"time"
)

// Outcome is the log name of what happened to a request.
type Outcome string

const (
	Approved          Outcome = "approved"
	Reused            Outcome = "reused"
	NotGated          Outcome = "not-gated"
	NoPrompt          Outcome = "no-prompt"
	WouldRefuse       Outcome = "would-refuse"
	Bypassed          Outcome = "bypassed"
	NoReason          Outcome = "no-reason"
	RefusedOrLocked   Outcome = "refused-or-locked"
	TimedOut          Outcome = "timed-out"
	SetupError        Outcome = "setup-error"
	SetupErrorAllowed Outcome = "setup-error-allowed"
	Escalated         Outcome = "escalated"
	Failed            Outcome = "failed"
	Interrupted       Outcome = "interrupted" // blueslip was signalled; the program got the signal too
)

// ExitCode returns Blue Slip's own exit code for o; own is false when the real
// program's exit code should be used instead.
func ExitCode(o Outcome) (code int, own bool) {
	switch o {
	case NoReason:
		return 80, true
	case RefusedOrLocked:
		return 81, true
	case TimedOut:
		return 82, true
	case SetupError:
		return 83, true
	case Escalated:
		return 84, true
	}
	return 0, false
}

// MsgArgs fill in a message.
type MsgArgs struct {
	Key, Target, Fault string
	Limit              time.Duration
}

// Message returns what to print on stderr for o, or "" for none.
func Message(o Outcome, a MsgArgs) string {
	switch o {
	case NoReason:
		what, retry := []string{}, `blueslip lodge "<why>"`
		if a.Key != "" {
			what = append(what, a.Key)
			retry += " --key " + quoteArg(a.Key)
		}
		if a.Target != "" {
			what = append(what, a.Target)
			retry += " --to " + quoteArg(a.Target)
		}
		return fmt.Sprintf("blueslip: no slip lodged for %s. This is intended, not a fault. "+
			"Lodge one and retry once: %s", strings.Join(what, " → "), retry)
	case RefusedOrLocked:
		return "blueslip: the owner refused, or the key agent is locked. Don't retry or work around it. " +
			"Tell the owner what you needed and stop."
	case TimedOut:
		return fmt.Sprintf("blueslip: no approval within %s. The owner may be away. "+
			"Don't retry or work around it; tell the owner and stop.", a.Limit)
	case SetupError:
		return fmt.Sprintf("blueslip: setup problem: %s. Run 'blueslip doctor'. Don't call ssh directly; tell the owner.", a.Fault)
	case Escalated:
		return "blueslip: several requests refused in a row. Stop and ask the owner."
	case SetupErrorAllowed:
		return fmt.Sprintf("blueslip: warning: setup problem: %s (log-only mode, so the request goes ahead). Run 'blueslip doctor'.", a.Fault)
	}
	return ""
}

// quoteArg quotes s for a shell when it holds anything but plain characters,
// so the retry line can be pasted as it is.
func quoteArg(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%+=:,./_-", r)) {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}
