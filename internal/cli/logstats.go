package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/store"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// Log outcomes that stats counts.
const (
	outcomeApproved              = "approved"
	outcomeWouldRefuse           = "would-refuse"
	outcomeRefusedOrLocked       = "refused-or-locked"
	outcomeTimedOut              = "timed-out"
	outcomeEscalated             = "escalated"
	outcomeNoReason              = "no-reason"
	defaultLogEntries            = 20
	msPerSecond                  = 1000
	middlePair                   = 2           // the mean of the two middle waits is their sum over this
	quickWaitMS            int64 = msPerSecond // a wait under this means no prompt was really shown
)

// Log prints log entries as JSON lines.
func Log(env *wrap.Env, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	last := fs.Int("last", defaultLogEntries, "show the last N entries")
	since := fs.Duration("since", 0, "only entries newer than this (e.g. 2h)")
	show := fs.Bool("show", false, "show the log the store's own way (on macOS, in TextEdit)")
	if fs.Parse(args) != nil || env.Store == nil {
		return exitUsage
	}
	if *show {
		return showLog(env)
	}
	from := time.Time{}
	if *since > 0 {
		from = env.Now().Add(-*since)
	}
	entries, err := env.Store.Entries(from)
	if err != nil {
		outln(env.Stderr, "blueslip:", err)
		return exitFailed
	}
	if *last > 0 && len(entries) > *last {
		entries = entries[len(entries)-*last:]
	}
	enc := json.NewEncoder(out)
	for i := range entries {
		if err := enc.Encode(&entries[i]); err != nil {
			continue // the reader went away; keep going as before
		}
	}
	return 0
}

// showLog shows the log the store's own way (decision 0043).
func showLog(env *wrap.Env) int {
	if err := env.Store.Show(); err != nil {
		outln(env.Stderr, "blueslip:", err)
		return exitFailed
	}
	return 0
}

func prompted(o string) bool {
	// would-refuse: a log-only request without a reason that the owner was still asked about
	switch o {
	case outcomeApproved, outcomeWouldRefuse, outcomeRefusedOrLocked, outcomeTimedOut, outcomeEscalated:
		return true
	}
	return false
}

// tally is what stats counts from the log.
type tally struct {
	waits    []int64
	noPrompt int
	perKey   map[string]map[string]int
	outcomes map[string]int
	noReason map[string]int
}

func newTally(entries []store.Entry) *tally {
	t := &tally{
		perKey:   map[string]map[string]int{},
		outcomes: map[string]int{},
		noReason: map[string]int{},
	}
	for i := range entries {
		t.add(&entries[i])
	}
	return t
}

func (t *tally) add(e *store.Entry) {
	t.outcomes[e.Outcome]++
	if prompted(e.Outcome) {
		t.waits = append(t.waits, e.WaitMS)
		if (e.Outcome == outcomeApproved || e.Outcome == outcomeWouldRefuse) && e.WaitMS < quickWaitMS {
			t.noPrompt++
		}
		if t.perKey[e.Key] == nil {
			t.perKey[e.Key] = map[string]int{}
		}
		t.perKey[e.Key][e.App]++
	}
	if e.Outcome == outcomeNoReason || e.Outcome == outcomeWouldRefuse {
		t.noReason[fmt.Sprintf("%s (%s)", e.App, e.Folder)]++
	}
}

// medianWait is the median of the waits in milliseconds, or 0 with none.
func (t *tally) medianWait() float64 {
	slices.Sort(t.waits)
	n := len(t.waits)
	switch {
	case n == 0:
		return 0
	case n%2 == 1:
		return float64(t.waits[n/2])
	default:
		return float64(t.waits[n/2-1]+t.waits[n/2]) / middlePair
	}
}

func (t *tally) render(out io.Writer, from time.Time) {
	outf(out, "since %s   prompts %d (no prompt shown %d)   median wait %.1f s\n",
		from.Format("2006-01-02 15:04"), len(t.waits), t.noPrompt, t.medianWait()/msPerSecond)
	for _, k := range sortedKeys(t.perKey) {
		total := 0
		apps := make([]string, 0, len(t.perKey[k]))
		for _, app := range sortedKeys(t.perKey[k]) {
			total += t.perKey[k][app]
			apps = append(apps, fmt.Sprintf("%s %d", app, t.perKey[k][app]))
		}
		outf(out, "  %-20s %3d  %s\n", k, total, " "+strings.Join(apps, " · "))
	}
	for _, o := range sortedKeys(t.outcomes) {
		if o != outcomeApproved {
			outf(out, "%s %d\n", o, t.outcomes[o])
		}
	}
	if len(t.noReason) > 0 {
		outln(out, "without a slip, by requester:")
		for _, k := range sortedKeys(t.noReason) {
			outf(out, "  %s %d\n", k, t.noReason[k])
		}
	}
}

// Stats prints counts: prompts, waits, per key and app, refusals, and the
// requests that came (or would have come) without a reason.
func Stats(env *wrap.Env, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.Bool("today", true, "since midnight (the default)")
	since := fs.Duration("since", 0, "since this long ago instead (e.g. 7d is 168h)")
	if fs.Parse(args) != nil || env.Store == nil {
		return exitUsage
	}
	now := env.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if *since > 0 {
		from = now.Add(-*since)
	}
	entries, err := env.Store.Entries(from)
	if err != nil {
		outln(env.Stderr, "blueslip:", err)
		return exitFailed
	}
	newTally(entries).render(out, from)
	return 0
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
