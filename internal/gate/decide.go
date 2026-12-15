package gate

import (
	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/store"
)

// Facts are what the wrapper found out about a request.
type Facts struct {
	Mode          config.Mode
	Gated         bool // the request will reach a configured key agent
	Reused        bool // a live shared connection will carry it
	OwnerTerminal bool
	Bypass        bool
	SetupFault    string
	Reason        *store.Reason
}

// Decision says whether to run the real program and how.
type Decision struct {
	Run     bool
	Outcome Outcome // set when the decision ends or labels the request; empty when the run decides
	Notice  bool
	Limit   bool // apply the approval limit
}

// Decide applies the rules in order (spec: "A gated request, step by step").
func Decide(f Facts) Decision {
	if f.Bypass && f.OwnerTerminal {
		return Decision{Run: true, Outcome: Bypassed}
	}
	if f.SetupFault != "" {
		return decideSetupFault(f)
	}
	return decideRequest(f)
}

// decideSetupFault is the rule for a request that arrives while setup is broken.
func decideSetupFault(f Facts) Decision {
	if f.Mode == config.Enforce {
		return Decision{Outcome: SetupError}
	}
	// log-only: go ahead; only a gated agent request waits for an approval
	return Decision{Run: true, Outcome: SetupErrorAllowed, Limit: f.Gated && !f.Reused && !f.OwnerTerminal}
}

// decideRequest is the rule for a request when setup is fine.
func decideRequest(f Facts) Decision {
	enforce := f.Mode == config.Enforce
	switch {
	case !f.Gated:
		return Decision{Run: true, Outcome: NotGated}
	case f.Reused:
		return Decision{Run: true, Outcome: Reused}
	case f.OwnerTerminal:
		return Decision{Run: true}
	case f.Reason == nil && enforce:
		return Decision{Outcome: NoReason}
	case f.Reason == nil:
		return Decision{Run: true, Outcome: WouldRefuse, Notice: true, Limit: true}
	}
	return Decision{Run: true, Notice: true, Limit: true}
}

// AfterRun escalates a refusal or timeout when this one reaches the threshold
// (enforce mode only). refusals counts earlier ones in the window.
func AfterRun(refusals, threshold int, o Outcome, mode config.Mode) Outcome {
	if mode == config.Enforce && (o == RefusedOrLocked || o == TimedOut) && refusals+1 >= threshold {
		return Escalated
	}
	return o
}
