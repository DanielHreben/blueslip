package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/DanielHreben/blueslip/internal/store"
	"github.com/DanielHreben/blueslip/internal/wrap"
)

// maxHookTextRunes caps the reason text taken from a command with no description.
const maxHookTextRunes = 80

type claudeToolInput struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type claudeHookInput struct {
	ToolName  string          `json:"tool_name"`
	ToolInput claudeToolInput `json:"tool_input"`
	Cwd       string          `json:"cwd"`
}

// Hook is `blueslip hook claude-code`: a Claude Code PreToolUse hook that
// records a reason for Bash commands matching the hook patterns. It never
// blocks Claude Code: it always exits 0 and writes nothing to stdout.
func Hook(env *wrap.Env, args []string, in io.Reader) int {
	if len(args) == 0 || args[0] != "claude-code" {
		outln(env.Stderr, "blueslip: hook: only 'claude-code' is supported")
		return 0
	}
	var h claudeHookInput
	if err := json.NewDecoder(in).Decode(&h); err != nil {
		outln(env.Stderr, "blueslip: hook: bad input:", err)
		return 0
	}
	if h.ToolName != "Bash" || !matchesAny(env.Cfg.HookPatterns, h.ToolInput.Command) {
		return 0
	}
	if env.Store == nil {
		outf(env.Stderr, "blueslip: hook: setup problem: %v\n", env.CfgErr)
		return 0
	}
	dir := h.Cwd
	if dir == "" {
		dir = env.Wd
	}
	recordHookReasons(env, hookText(&h), dir, cdTargets(h.ToolInput.Command, dir))
	return 0
}

// hookText is the reason text: the command's description, else the command itself, cut short.
func hookText(h *claudeHookInput) string {
	text := h.ToolInput.Description
	if text == "" {
		text = h.ToolInput.Command
		if r := []rune(text); len(r) > maxHookTextRunes {
			text = string(r[:maxHookTextRunes])
		}
	}
	return text
}

// recordHookReasons lodges one reason per distinct folder: dir and the folders the command cds into.
func recordHookReasons(env *wrap.Env, text, dir string, cds []string) {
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
			Text: text, Folder: folder, App: "claude",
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
