package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/store"
)

func seed(t *testing.T, te *testEnv) {
	t.Helper()
	at := func(h int) time.Time { return te.now.Add(-time.Duration(h) * time.Hour) }
	entries := []store.Entry{
		// yesterday: excluded from --today
		{Time: at(30), Outcome: outcomeApproved, Key: keyName, App: appClaude, WaitMS: 9000},
		{Time: at(3), Outcome: outcomeApproved, Key: keyName, App: appClaude, WaitMS: 6000},
		{Time: at(3), Outcome: outcomeApproved, Key: keyName, App: appClaude, WaitMS: 200},
		{Time: at(2), Outcome: outcomeApproved, Key: keyName, App: "Terminal", WaitMS: 8000},
		{Time: at(2), Outcome: outcomeRefusedOrLocked, Key: "other-key", App: appClaude, WaitMS: 4000},
		{Time: at(1), Outcome: outcomeWouldRefuse, Key: keyName, App: "node", Folder: "/r/webapp", WaitMS: 100},
		{Time: at(1), Outcome: outcomeNoReason, Key: keyName, App: "node", Folder: "/r/webapp"},
		{Time: at(1), Outcome: "reused", Key: keyName, App: appClaude},
	}
	for i := range entries {
		te.appendEntry(t, &entries[i])
	}
}

func TestStatsCounts(t *testing.T) {
	te := newEnv(t)
	seed(t, te)
	var out bytes.Buffer
	if code := Stats(&te.env, []string{"--today"}, &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	s := out.String()
	for _, want := range []string{
		"prompts 5",         // approved x3 today + refused + would-refuse
		"no prompt shown 2", // the 200 ms and 100 ms ones
		"median wait 4.0 s", // of 100, 200, 4000, 6000, 8000
		keyName,
		"refused-or-locked 1",
		"no-reason 1",
		"would-refuse 1",
		"node (/r/webapp) 2",
		"without a slip, by requester:",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
}

func TestLogLast(t *testing.T) {
	te := newEnv(t)
	seed(t, te)
	var out bytes.Buffer
	if code := Log(&te.env, []string{"--last", "2"}, &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"outcome":"reused"`) {
		t.Fatalf("got %q", lines)
	}
}

func TestStatsCountsWouldRefuseAsPrompt(t *testing.T) {
	te := newEnv(t)
	te.appendEntry(t, &store.Entry{
		Time: te.now.Add(-time.Hour), Outcome: outcomeWouldRefuse, Key: keyName, App: appClaude, WaitMS: 7000,
	})
	var out bytes.Buffer
	Stats(&te.env, nil, &out)
	if !strings.Contains(out.String(), "prompts 1") {
		t.Fatalf("%s", out.String())
	}
}

// showingStore records Show calls and fails them with err.
type showingStore struct {
	store.Store

	shown int
	err   error
}

func (s *showingStore) Show() error { s.shown++; return s.err }

func TestLogShow(t *testing.T) {
	te := newEnv(t)
	st := &showingStore{Store: te.env.Store}
	te.env.Store = st
	var out bytes.Buffer
	if code := Log(&te.env, []string{"--show"}, &out); code != 0 || st.shown != 1 || out.Len() != 0 {
		t.Fatalf("exit %d, shown %d, out %q", code, st.shown, out.String())
	}
	st.err = errors.New("no editor")
	var errOut bytes.Buffer
	te.env.Stderr = &errOut
	code := Log(&te.env, []string{"--show"}, &out)
	if code != exitFailed || !strings.Contains(errOut.String(), "no editor") {
		t.Fatalf("exit %d: %q", code, errOut.String())
	}
}
