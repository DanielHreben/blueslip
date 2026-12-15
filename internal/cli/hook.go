package cli

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/DanielHreben/blueslip/internal/integration"
	"github.com/DanielHreben/blueslip/internal/store"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// maxHookTextRunes caps the reason text taken from a command with no description.
const maxHookTextRunes = 80

// Hook is `blueslip hook <agent>`: the agent's hook, called before it runs a
// tool. It lodges a slip for shell commands matching the hook patterns. It
// never blocks the agent: it always exits 0 and writes nothing to stdout.
func Hook(env *wrap.Env, args []string, in io.Reader) int {
	all := integration.All(integrationOptions(env))
	names := make([]string, 0, len(all))
	for _, i := range all {
		names = append(names, i.Name())
	}
	if len(args) == 0 {
		outln(env.Stderr, "blueslip: hook: name the agent:", strings.Join(names, ", "))
		return 0
	}
	agent, ok := integration.Lookup(args[0], integrationOptions(env))
	if !ok {
		outf(env.Stderr, "blueslip: hook: no integration %q; there's %s\n", args[0], strings.Join(names, ", "))
		return 0
	}
	call, err := agent.ParseHook(in)
	if err != nil {
		outln(env.Stderr, "blueslip: hook:", err)
		return 0
	}
	if call.Command == "" || !matchesAny(env.Cfg.HookPatterns, call.Command) {
		return 0
	}
	if env.Store == nil {
		outf(env.Stderr, "blueslip: hook: setup problem: %v\n", env.CfgErr)
		return 0
	}
	dir := call.Dir
	if dir == "" {
		dir = env.Wd
	}
	recordHookReasons(env, agent.App(), hookText(&call), dir, cdTargets(call.Command, dir))
	return 0
}

// integrationOptions tells integrations about this install: hooks run
// blueslip through the link install makes, which survives upgrades (0042).
func integrationOptions(env *wrap.Env) integration.Options {
	return integration.Options{Home: homeOf(env), Blueslip: filepath.Join(binDir(env), "blueslip")}
}

// hookText is the reason text: the command's description, else the command itself, cut short.
func hookText(c *integration.Call) string {
	text := c.Description
	if text == "" {
		text = c.Command
		if r := []rune(text); len(r) > maxHookTextRunes {
			text = string(r[:maxHookTextRunes])
		}
	}
	return text
}

// recordHookReasons lodges one reason per distinct folder: dir and the folders the command cds into.
func recordHookReasons(env *wrap.Env, app, text, dir string, cds []string) {
	now := env.Now()
	seen := map[string]bool{}
	for _, d := range append([]string{dir}, cds...) {
		folder := folderOf(d)
		if seen[folder] {
			continue
		}
		seen[folder] = true
		r := store.Reason{
			ID: newID(), Created: now, Expires: now.Add(env.Cfg.ReasonTTL),
			Text: text, Folder: folder, App: app,
		}
		if err := env.Store.PutReason(r); err != nil {
			outln(env.Stderr, "blueslip: hook:", err)
		}
	}
}

// cdRe finds `cd <dir>` at the start of the command or after &&, ||, ; or a newline.
var cdRe = regexp.MustCompile(`(?:^|&&|\|\||;|\n)\s*cd\s+(?:"([^"]*)"|'([^']*)'|([^\s;&|]+))`)

// cdTargets lists the folders the command cds into, resolved against cwd: the
// git or ssh that follows runs there, so the reason must cover them too.
func cdTargets(command, cwd string) []string {
	var out []string
	for _, m := range cdRe.FindAllStringSubmatch(command, -1) {
		d := m[1] + m[2] + m[3]
		if d == "" || d == "-" {
			continue
		}
		if d == "~" || strings.HasPrefix(d, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				continue
			}
			d = filepath.Join(home, strings.TrimPrefix(d, "~"))
		} else if !filepath.IsAbs(d) {
			d = filepath.Join(cwd, d)
		}
		out = append(out, d)
	}
	return out
}

func matchesAny(patterns []string, s string) bool {
	for _, p := range patterns {
		if re, err := regexp.Compile(p); err == nil && re.MatchString(s) {
			return true
		}
	}
	return false
}
