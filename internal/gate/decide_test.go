package gate

import (
	"testing"

	"github.com/DanielHreben/blueslip/internal/config"
	"github.com/DanielHreben/blueslip/internal/store"
)

func TestDecideTable(t *testing.T) {
	r := &store.Reason{ID: "r"}
	enforce, logOnly := config.Enforce, config.LogOnly
	cases := []struct {
		name string
		f    Facts
		want Decision
	}{
		{
			"bypass owner",
			Facts{Mode: enforce, Gated: true, Bypass: true, OwnerTerminal: true, SetupFault: "x"},
			Decision{Run: true, Outcome: Bypassed},
		},
		{"bypass ignored for agents", Facts{Mode: enforce, Gated: true, Bypass: true}, Decision{Outcome: NoReason}},
		{"setup enforce", Facts{Mode: enforce, Gated: true, SetupFault: "x"}, Decision{Outcome: SetupError}},
		{
			"setup log-only",
			Facts{Mode: logOnly, Gated: true, SetupFault: "x"},
			Decision{Run: true, Outcome: SetupErrorAllowed, Limit: true},
		},
		{"not gated", Facts{Mode: enforce}, Decision{Run: true, Outcome: NotGated}},
		{"reused", Facts{Mode: enforce, Gated: true, Reused: true}, Decision{Run: true, Outcome: Reused}},
		{"owner terminal", Facts{Mode: enforce, Gated: true, OwnerTerminal: true}, Decision{Run: true}},
		{"no reason enforce", Facts{Mode: enforce, Gated: true}, Decision{Outcome: NoReason}},
		{
			"no reason log-only",
			Facts{Mode: logOnly, Gated: true},
			Decision{Run: true, Outcome: WouldRefuse, Notice: true, Limit: true},
		},
		{"reason", Facts{Mode: enforce, Gated: true, Reason: r}, Decision{Run: true, Notice: true, Limit: true}},
	}
	for _, c := range cases {
		if got := Decide(c.f); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
}

func TestAfterRunEscalation(t *testing.T) {
	enforce, logOnly := config.Enforce, config.LogOnly
	cases := []struct {
		refusals, threshold int
		o                   Outcome
		mode                config.Mode
		want                Outcome
	}{
		{2, 3, RefusedOrLocked, enforce, Escalated},
		{2, 3, TimedOut, enforce, Escalated},
		{1, 3, RefusedOrLocked, enforce, RefusedOrLocked},
		{5, 3, RefusedOrLocked, logOnly, RefusedOrLocked},
		{5, 3, Approved, enforce, Approved},
		{5, 3, NoReason, enforce, NoReason},
	}
	for _, c := range cases {
		if got := AfterRun(c.refusals, c.threshold, c.o, c.mode); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestDecideSetupFaultLimitsOnlyGatedAgentRequests(t *testing.T) {
	logOnly := config.LogOnly
	cases := []struct {
		name string
		f    Facts
		want Decision
	}{
		{"not gated", Facts{Mode: logOnly, SetupFault: "x"}, Decision{Run: true, Outcome: SetupErrorAllowed}},
		{
			"owner terminal",
			Facts{Mode: logOnly, Gated: true, OwnerTerminal: true, SetupFault: "x"},
			Decision{Run: true, Outcome: SetupErrorAllowed},
		},
		{
			"reused",
			Facts{Mode: logOnly, Gated: true, Reused: true, SetupFault: "x"},
			Decision{Run: true, Outcome: SetupErrorAllowed},
		},
		{
			"gated agent",
			Facts{Mode: logOnly, Gated: true, SetupFault: "x"},
			Decision{Run: true, Outcome: SetupErrorAllowed, Limit: true},
		},
	}
	for _, c := range cases {
		if got := Decide(c.f); got != c.want {
			t.Errorf("%s: got %+v want %+v", c.name, got, c.want)
		}
	}
}
