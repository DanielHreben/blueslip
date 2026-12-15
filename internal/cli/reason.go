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

// Main runs a subcommand; `lodge` records a reason. Anything else prints usage.
func Main(env wrap.Env, argv0 string, args []string, stdin io.Reader, stdout io.Writer) int {
	if len(args) == 0 {
		return usage(env)
	}
	switch args[0] {
	case "lodge":
		return Reason(env, args[1:])
	case "doctor":
		return Doctor(env, stdout)
	case "install":
		return Install(env, args[1:], stdin, stdout)
	case "hook":
		return Hook(env, args[1:], stdin)
	case "log":
		return Log(env, args[1:], stdout)
	case "stats":
		return Stats(env, args[1:], stdout)
	case "mark":
		if len(args) != 2 {
			return 2
		}
		if err := wrap.Mark(env.Paths, args[1]); err != nil {
			fmt.Fprintln(env.Stderr, "blueslip:", err)
			return 1
		}
		return 0
	}
	if strings.ContainsAny(args[0], " \t") { // looks like a reason without the verb
		rest := ""
		var restSb52 strings.Builder
		for _, a := range args[1:] {
			if strings.ContainsAny(a, " \t") {
				a = fmt.Sprintf("%q", a)
			}
			restSb52.WriteString(" " + a)
		}
		rest += restSb52.String()
		fmt.Fprintf(env.Stderr, "blueslip: did you mean: blueslip lodge %q%s\n", args[0], rest)
	}
	return usage(env)
}

func usage(env wrap.Env) int {
	fmt.Fprintln(env.Stderr, `usage: blueslip lodge "<why>" [--key K] [--to HOST] [--repo PATH] [--ttl D]`)
	fmt.Fprintln(env.Stderr, "       blueslip doctor | install | log | stats | hook claude-code")
	return 2
}

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.WaitDelay = 500 * time.Millisecond
	if out, err := cmd.Output(); err == nil {
		if top := strings.TrimSpace(string(out)); top != "" {
			return canon(top)
		}
	}
	return canon(dir)
}

// Reason records why the next requests from this folder are needed.
func Reason(env wrap.Env, args []string) int {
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
			return 2
		}
		rest = fs.Args()
		if len(rest) > 0 {
			text = append(text, rest[0])
			rest = rest[1:]
		}
	}
	reason := strings.TrimSpace(strings.Join(text, " "))
	if reason == "" {
		fmt.Fprintln(env.Stderr, `blueslip: a reason is needed, e.g. blueslip lodge "push the spec"`)
		return 2
	}
	if *ttl <= 0 {
		fmt.Fprintln(env.Stderr, "blueslip: --ttl must be positive")
		return 2
	}
	if env.Store == nil {
		fmt.Fprintf(env.Stderr, "blueslip: setup problem: %v. Run 'blueslip doctor'.\n", env.CfgErr)
		return 83
	}
	folder := folderOf(env.Wd)
	target := *to
	if *repo != "" {
		folder = canon(*repo)
		if target == "" {
			target = folder
		}
	}
	var app string
	if anc, err := env.Proc.Ancestors(env.PPID); err == nil {
		app, _ = procinfo.Classify(anc, false, env.Cfg.AgentApps, env.Cfg.TerminalApps)
	}
	now := env.Now()
	r := store.Reason{ID: newID(), Created: now, Expires: now.Add(*ttl), Text: reason, Key: *key, Target: target, Folder: folder, App: app}
	if err := env.Store.PutReason(r); err != nil {
		fmt.Fprintf(env.Stderr, "blueslip: setup problem: %v. Run 'blueslip doctor'.\n", err)
		return 83
	}
	fmt.Fprintf(env.Stderr, "blueslip: slip lodged for %s (expires %s)\n", folder, r.Expires.Format("15:04:05"))
	return 0
}
