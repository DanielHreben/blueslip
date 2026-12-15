package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/wrap"
)

// Log prints log entries as JSON lines.
func Log(env wrap.Env, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	last := fs.Int("last", 20, "show the last N entries")
	since := fs.Duration("since", 0, "only entries newer than this (e.g. 2h)")
	if fs.Parse(args) != nil || env.Store == nil {
		return 2
	}
	from := time.Time{}
	if *since > 0 {
		from = env.Now().Add(-*since)
	}
	entries, err := env.Store.Entries(from)
	if err != nil {
		fmt.Fprintln(env.Stderr, "blueslip:", err)
		return 1
	}
	if *last > 0 && len(entries) > *last {
		entries = entries[len(entries)-*last:]
	}
	enc := json.NewEncoder(out)
	for _, e := range entries {
		enc.Encode(e)
	}
	return 0
}

func prompted(o string) bool {
	// would-refuse: a log-only request without a reason that the owner was still asked about
	return o == "approved" || o == "would-refuse" || o == "refused-or-locked" || o == "timed-out" || o == "escalated"
}

// Stats prints counts: prompts, waits, per key and app, refusals, and the
// requests that came (or would have come) without a reason.
func Stats(env wrap.Env, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.Bool("today", true, "since midnight (the default)")
	since := fs.Duration("since", 0, "since this long ago instead (e.g. 7d is 168h)")
	if fs.Parse(args) != nil || env.Store == nil {
		return 2
	}
	now := env.Now()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if *since > 0 {
		from = now.Add(-*since)
	}
	entries, err := env.Store.Entries(from)
	if err != nil {
		fmt.Fprintln(env.Stderr, "blueslip:", err)
		return 1
	}
	var waits []int64
	noPrompt := 0
	perKey := map[string]map[string]int{}
	outcomes := map[string]int{}
	noReason := map[string]int{}
	for _, e := range entries {
		outcomes[e.Outcome]++
		if prompted(e.Outcome) {
			waits = append(waits, e.WaitMS)
			if (e.Outcome == "approved" || e.Outcome == "would-refuse") && e.WaitMS < 1000 {
				noPrompt++
			}
			if perKey[e.Key] == nil {
				perKey[e.Key] = map[string]int{}
			}
			perKey[e.Key][e.App]++
		}
		if e.Outcome == "no-reason" || e.Outcome == "would-refuse" {
			noReason[fmt.Sprintf("%s (%s)", e.App, e.Folder)]++
		}
	}
	sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
	median := 0.0
	if n := len(waits); n > 0 {
		if n%2 == 1 {
			median = float64(waits[n/2])
		} else {
			median = float64(waits[n/2-1]+waits[n/2]) / 2
		}
	}
	fmt.Fprintf(out, "since %s   prompts %d (no prompt shown %d)   median wait %.1f s\n",
		from.Format("2006-01-02 15:04"), len(waits), noPrompt, median/1000)
	for _, k := range sortedKeys(perKey) {
		total := 0
		line := ""
		var lineSb102 strings.Builder
		for _, app := range sortedKeys(perKey[k]) {
			total += perKey[k][app]
			lineSb102.WriteString(fmt.Sprintf(" · %s %d", app, perKey[k][app]))
		}
		line += lineSb102.String()
		fmt.Fprintf(out, "  %-20s %3d  %s\n", k, total, line[3:])
	}
	for _, o := range sortedKeys(outcomes) {
		if o != "approved" {
			fmt.Fprintf(out, "%s %d\n", o, outcomes[o])
		}
	}
	if len(noReason) > 0 {
		fmt.Fprintln(out, "without a slip, by requester:")
		for _, k := range sortedKeys(noReason) {
			fmt.Fprintf(out, "  %s %d\n", k, noReason[k])
		}
	}
	return 0
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
