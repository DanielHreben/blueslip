package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/DanielHreben/blueslip/internal/store"
)

func seed(te *testEnv) {
	at := func(h int) time.Time { return te.now.Add(-time.Duration(h) * time.Hour) }
	for _, e := range []store.Entry{
		{Time: at(30), Outcome: "approved", Key: "work-key", App: "claude", WaitMS: 9000}, // yesterday: excluded from --today
		{Time: at(3), Outcome: "approved", Key: "work-key", App: "claude", WaitMS: 6000},
		{Time: at(3), Outcome: "approved", Key: "work-key", App: "claude", WaitMS: 200},
		{Time: at(2), Outcome: "approved", Key: "work-key", App: "Terminal", WaitMS: 8000},
		{Time: at(2), Outcome: "refused-or-locked", Key: "other-key", App: "claude", WaitMS: 4000},
		{Time: at(1), Outcome: "would-refuse", Key: "work-key", App: "node", Folder: "/r/webapp", WaitMS: 100},
		{Time: at(1), Outcome: "no-reason", Key: "work-key", App: "node", Folder: "/r/webapp"},
		{Time: at(1), Outcome: "reused", Key: "work-key", App: "claude"},
	} {
		te.st.Append(e)
	}
}

func TestStatsCounts(t *testing.T) {
	te := newEnv(t)
	seed(te)
	var out bytes.Buffer
	if code := Stats(te.env, []string{"--today"}, &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	s := out.String()
	for _, want := range []string{
		"prompts 5",         // approved x3 today + refused + would-refuse
		"no prompt shown 2", // the 200 ms and 100 ms ones
		"median wait 4.0 s", // of 100, 200, 4000, 6000, 8000
		"work-key",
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
	seed(te)
	var out bytes.Buffer
	if code := Log(te.env, []string{"--last", "2"}, &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"outcome":"reused"`) {
		t.Fatalf("got %q", lines)
	}
}

func TestStatsCountsWouldRefuseAsPrompt(t *testing.T) {
	te := newEnv(t)
	te.st.Append(store.Entry{Time: te.now.Add(-time.Hour), Outcome: "would-refuse", Key: "work-key", App: "claude", WaitMS: 7000})
	var out bytes.Buffer
	Stats(te.env, nil, &out)
	if !strings.Contains(out.String(), "prompts 1") {
		t.Fatalf("%s", out.String())
	}
}
