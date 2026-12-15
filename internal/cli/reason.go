// Package cli is Blue Slip's own commands: record a reason, read the log,
// check and install the setup, and the agent hooks.
package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/DanielHreben/blueslip/internal/procinfo"
	"github.com/DanielHreben/blueslip/internal/store"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

const (
	idBytes        = 8
	gitTopTimeout  = 2 * time.Second
	gitTopWaitTime = 500 * time.Millisecond
)

// Main runs a subcommand; `lodge` records a reason. Anything else prints usage.
func Main(env *wrap.Env, _ string, args []string, stdin io.Reader, stdout io.Writer) int {
	if len(args) == 0 {
		return usage(env)
	}
	verbs := map[string]func([]string) int{
		"lodge":     func(a []string) int { return Reason(env, a) },
		"doctor":    func([]string) int { return Doctor(env, stdout) },
		"install":   func(a []string) int { return Install(env, a, stdin, stdout) },
		"uninstall": func(a []string) int { return Uninstall(env, a, stdin, stdout) },
		"hook":      func(a []string) int { return Hook(env, a, stdin) },
		"log":       func(a []string) int { return Log(env, a, stdout) },
		"stats":     func(a []string) int { return Stats(env, a, stdout) },
		"mark":      func(a []string) int { return mark(env, a) },
	}
	if run, ok := verbs[args[0]]; ok {
		return run(args[1:])
	}
	if strings.ContainsAny(args[0], " \t") { // looks like a reason without the verb
		outf(env.Stderr, "blueslip: did you mean: blueslip lodge %q%s\n", args[0], quoteArgs(args[1:]))
	}
	return usage(env)
}

// mark is `blueslip mark <name>`; args are what follows the verb.
func mark(env *wrap.Env, args []string) int {
	if len(args) != 1 {
		return exitUsage
	}
	if err := wrap.Mark(&env.Paths, args[0]); err != nil {
		outln(env.Stderr, "blueslip:", err)
		return exitFailed
	}
	return 0
}

// quoteArgs joins args, each led by a space, quoting those that hold whitespace.
func quoteArgs(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		if strings.ContainsAny(a, " \t") {
			a = fmt.Sprintf("%q", a)
		}
		quoted = append(quoted, " "+a)
	}
	return strings.Join(quoted, "")
}

// capTTL cuts a lifetime longer than reason_ttl_max to it, saying so.
func capTTL(env *wrap.Env, ttl time.Duration) time.Duration {
	if limit := env.Cfg.ReasonTTLMax; ttl > limit {
		outf(env.Stderr, "blueslip: --ttl %s is longer than reason_ttl_max; the slip lasts %s\n", ttl, limit)
		return limit
	}
	return ttl
}

func usage(env *wrap.Env) int {
	outln(env.Stderr, `usage: blueslip lodge "<why>" [--key K] [--to HOST] [--repo PATH] [--ttl D]`)
	outln(env.Stderr, "       blueslip doctor | install | uninstall | stats | hook <agent>")
	outln(env.Stderr, "       blueslip log [--last N] [--since D] [--show]")
	return exitUsage
}

// newID is a random hex id. rand.Read never returns an error: since Go 1.24 it
// crashes the program instead, so there's nothing to check.
func newID() string {
	b := make([]byte, idBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func canon(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// folderOf is the git top level of dir, or dir itself.
func folderOf(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gitTopTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.WaitDelay = gitTopWaitTime
	if out, err := cmd.Output(); err == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			return canon(top)
		}
	}
	return canon(dir)
}

// reasonFlags is what `blueslip lodge` was given.
type reasonFlags struct {
	text          string
	key, to, repo string
	ttl           time.Duration
}

// parseReason reads flags and the reason words, which may come before, between or after the flags.
func parseReason(env *wrap.Env, args []string) (reasonFlags, bool) {
	fs := flag.NewFlagSet("blueslip lodge", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	key := fs.String("key", "", "key name the reason is for")
	to := fs.String("to", "", "host (or repo path) the reason is for")
	repo := fs.String("repo", "", "repo the reason is for (signing)")
	ttl := fs.Duration("ttl", env.Cfg.ReasonTTL, "how long the reason lasts")
	var text []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return reasonFlags{}, false
		}
		rest = fs.Args()
		if len(rest) > 0 {
			text = append(text, rest[0])
			rest = rest[1:]
		}
	}
	return reasonFlags{
		text: strings.TrimSpace(strings.Join(text, " ")),
		key:  *key, to: *to, repo: *repo, ttl: *ttl,
	}, true
}

// Reason records why the next requests from this folder are needed.
func Reason(env *wrap.Env, args []string) int {
	f, ok := parseReason(env, args)
	if !ok {
		return exitUsage
	}
	if f.text == "" {
		outln(env.Stderr, `blueslip: a reason is needed, e.g. blueslip lodge "push the spec"`)
		return exitUsage
	}
	if f.ttl <= 0 {
		outln(env.Stderr, "blueslip: --ttl must be positive")
		return exitUsage
	}
	if env.Store == nil {
		outf(env.Stderr, "blueslip: setup problem: %v. Run 'blueslip doctor'.\n", env.CfgErr)
		return exitSetupProblem
	}
	folder := folderOf(env.Wd)
	target := f.to
	if f.repo != "" {
		folder = canon(f.repo)
		if target == "" {
			target = folder
		}
	}
	var app string
	if anc, err := env.Proc.Ancestors(env.PPID); err == nil {
		app, _ = procinfo.Classify(anc, false, env.Cfg.AgentApps, env.Cfg.TerminalApps)
	}
	now := env.Now()
	r := store.Reason{
		ID: newID(), Created: now, Expires: now.Add(capTTL(env, f.ttl)),
		Text: f.text, Key: f.key, Target: target, Folder: folder, App: app,
	}
	if err := env.Store.PutReason(r); err != nil {
		outf(env.Stderr, "blueslip: setup problem: %v. Run 'blueslip doctor'.\n", err)
		return exitSetupProblem
	}
	outf(env.Stderr, "blueslip: slip lodged for %s (expires %s)\n", folder, r.Expires.Format("15:04:05"))
	return 0
}
