package integration

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/DanielHreben/blueslip/internal/jsonedit"
	"github.com/DanielHreben/blueslip/internal/setup"
)

// ClaudeCodeName is Claude Code's integration.
const ClaudeCodeName = "claude-code"

const (
	preToolUse = "PreToolUse"
	bashTool   = "Bash"
	hookName   = "hook " + ClaudeCodeName
	checkName  = "hook " + ClaudeCodeName
)

// claudeCode installs a PreToolUse hook for Bash in ~/.claude/settings.json.
type claudeCode struct {
	dir      string // ~/.claude
	settings string // ~/.claude/settings.json
	command  string // the hook's command line
}

func newClaudeCode(o Options) *claudeCode {
	dir := filepath.Join(o.Home, ".claude")
	return &claudeCode{
		dir: dir, settings: filepath.Join(dir, "settings.json"), command: shellQuote(o.Blueslip) + " " + hookName,
	}
}

// shellQuote quotes p for a shell when it needs it.
func shellQuote(p string) string {
	if p != "" && !strings.ContainsAny(p, " \t\n'\"\\$`;&|<>()*?[]#~!{}") {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

func (*claudeCode) Name() string { return ClaudeCodeName }
func (*claudeCode) App() string  { return "claude" }

func (c *claudeCode) Found() bool {
	fi, err := os.Stat(c.dir)
	return err == nil && fi.IsDir()
}

type claudeToolInput struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type claudeHookInput struct {
	ToolName  string          `json:"tool_name"`
	ToolInput claudeToolInput `json:"tool_input"`
	Cwd       string          `json:"cwd"`
}

// ParseHook reads Claude Code's PreToolUse input; only Bash runs commands.
func (*claudeCode) ParseHook(in io.Reader) (Call, error) {
	var h claudeHookInput
	if err := json.NewDecoder(in).Decode(&h); err != nil {
		return Call{}, fmt.Errorf("bad input: %w", err)
	}
	if h.ToolName != bashTool {
		return Call{}, nil
	}
	return Call{Command: h.ToolInput.Command, Description: h.ToolInput.Description, Dir: h.Cwd}, nil
}

// hookState is what the settings hold of Blue Slip's hook.
type hookState int

const (
	hookMissing hookState = iota
	hookInstalled
	hookOutdated // ours, but not the command or matcher install would write
)

// isOurs reports whether a hook command runs some blueslip's Claude Code hook.
func isOurs(command string) bool {
	fields := strings.Fields(command)
	if len(fields) != 3 || fields[1] != "hook" || fields[2] != ClaudeCodeName {
		return false
	}
	return filepath.Base(strings.Trim(fields[0], `'"`)) == "blueslip"
}

// Install adds the hook, replacing any older blueslip hook.
func (c *claudeCode) Install() ([]setup.Change, error) {
	state, err := c.state()
	if err != nil {
		return nil, fmt.Errorf("%w; %s", err, c.manualAdd())
	}
	if state == hookInstalled {
		return nil, nil
	}
	verb := "add"
	if state == hookOutdated {
		verb = "update"
	}
	return []setup.Change{{
		Describe: fmt.Sprintf("%s Claude Code's hook in %s: %s before each Bash command", verb, c.settings, c.command),
		Apply: func() (setup.Record, error) {
			if _, err := jsonedit.Edit(c.settings, c.add, stripOurs); err != nil {
				return setup.Record{}, fmt.Errorf("%w; %s", err, c.manualAdd())
			}
			return setup.Record{Kind: setup.KindHook, Target: ClaudeCodeName, Value: c.settings}, nil
		},
	}}, nil
}

// Remove takes out every blueslip hook.
func (c *claudeCode) Remove() ([]setup.Change, error) {
	state, err := c.state()
	if err != nil {
		return nil, fmt.Errorf("%w; %s", err, c.manualRemove())
	}
	if state == hookMissing {
		return nil, nil
	}
	return []setup.Change{{
		Describe: "remove Claude Code's blueslip hook from " + c.settings,
		Apply: func() (setup.Record, error) {
			remove := func(root *jsonedit.Value) (bool, error) { return removeOurs(root), nil }
			if _, err := jsonedit.Edit(c.settings, remove, stripOurs); err != nil {
				return setup.Record{}, fmt.Errorf("%w; %s", err, c.manualRemove())
			}
			return setup.Record{Kind: setup.KindHook, Target: ClaudeCodeName, Value: c.settings}, nil
		},
	}}, nil
}

// stripOurs is removeOurs as a jsonedit.Strip: what an edit may touch.
func stripOurs(root *jsonedit.Value) { removeOurs(root) }

// removeOurs takes every blueslip hook out of PreToolUse, then any entry,
// list or hooks object left empty by that. It reports whether it removed any.
func removeOurs(root *jsonedit.Value) bool {
	hooks := root.Get("hooks")
	list := hooks.Get(preToolUse)
	if list == nil || list.Kind != jsonedit.KindArray {
		return false
	}
	removed := false
	var keep []*jsonedit.Value
	for _, entry := range list.Items {
		removed = removeFromEntry(entry) || removed
		if inner := entry.Get("hooks"); inner == nil || inner.Kind != jsonedit.KindArray || len(inner.Items) > 0 {
			keep = append(keep, entry) // an entry is dropped only when taking ours out left it empty
		}
	}
	list.Items = keep
	if len(keep) == 0 {
		hooks.Delete(preToolUse)
	}
	if len(hooks.Members) == 0 {
		root.Delete("hooks")
	}
	return removed
}

// removeFromEntry takes blueslip hooks out of one PreToolUse entry,
// reporting whether it took any.
func removeFromEntry(entry *jsonedit.Value) bool {
	inner := entry.Get("hooks")
	if inner == nil || inner.Kind != jsonedit.KindArray {
		return false
	}
	removed := false
	var others []*jsonedit.Value
	for _, h := range inner.Items {
		if isOurs(h.Get("command").String()) {
			removed = true
			continue
		}
		others = append(others, h)
	}
	inner.Items = others
	return removed
}

// Check says whether the hook is installed.
func (c *claudeCode) Check() setup.Check {
	state, err := c.state()
	switch {
	case err != nil:
		return setup.Check{Name: checkName, WarnOnly: true, Detail: err.Error(), Fix: c.manualAdd()}
	case state == hookInstalled:
		return setup.Check{Name: checkName, OK: true, Detail: "installed in " + c.settings}
	case state == hookOutdated:
		return setup.Check{
			Name: checkName, WarnOnly: true, Detail: "an older blueslip hook is in " + c.settings,
			Fix: "run 'blueslip install' to update it",
		}
	default:
		return setup.Check{
			Name: checkName, WarnOnly: true, Detail: "not installed, so Claude Code's commands lodge no slips",
			Fix: "run 'blueslip install' to add it (optional)",
		}
	}
}

// state reads the settings; an error means they can't be read.
func (c *claudeCode) state() (hookState, error) {
	b, err := os.ReadFile(c.settings)
	if errors.Is(err, os.ErrNotExist) {
		return hookMissing, nil
	}
	if err != nil {
		return hookMissing, fmt.Errorf("can't read %s: %w", c.settings, err)
	}
	root, err := jsonedit.Parse(b)
	if err != nil {
		return hookMissing, fmt.Errorf("%s isn't JSON Blue Slip can read: %w", c.settings, err)
	}
	state := hookMissing
	for _, entry := range root.Get("hooks").Get(preToolUse).Elems() {
		for _, h := range entry.Get("hooks").Elems() {
			cmd := h.Get("command").String()
			if cmd == c.command && entry.Get("matcher").String() == bashTool {
				return hookInstalled, nil
			}
			if isOurs(cmd) {
				state = hookOutdated
			}
		}
	}
	return state, nil
}

// entry is the PreToolUse entry install adds.
func (c *claudeCode) entry() *jsonedit.Value {
	hook := &jsonedit.Value{Kind: jsonedit.KindObject}
	hook.Set("type", jsonedit.Str("command"))
	hook.Set("command", jsonedit.Str(c.command))
	e := &jsonedit.Value{Kind: jsonedit.KindObject}
	e.Set("matcher", jsonedit.Str(bashTool))
	e.Set("hooks", &jsonedit.Value{Kind: jsonedit.KindArray, Items: []*jsonedit.Value{hook}})
	return e
}

// manualAdd says what to add by hand.
func (c *claudeCode) manualAdd() string {
	snippet := jsonedit.Encode(c.entry(), "  ")
	return fmt.Sprintf("add this to the \"hooks\" → %q list in %s (and remove any older blueslip entry):\n%s",
		preToolUse, c.settings, snippet)
}

func (c *claudeCode) manualRemove() string {
	return fmt.Sprintf("remove the entry running %q from \"hooks\" → %q in %s", c.command, preToolUse, c.settings)
}

// add replaces any hook of ours with the current one.
func (c *claudeCode) add(root *jsonedit.Value) (bool, error) {
	removeOurs(root)
	hooks := root.Get("hooks")
	if hooks == nil {
		hooks = &jsonedit.Value{Kind: jsonedit.KindObject}
		root.Set("hooks", hooks)
	}
	if hooks.Kind != jsonedit.KindObject {
		return false, errors.New(`"hooks" isn't an object`)
	}
	list := hooks.Get(preToolUse)
	if list == nil {
		list = &jsonedit.Value{Kind: jsonedit.KindArray}
		hooks.Set(preToolUse, list)
	}
	if list.Kind != jsonedit.KindArray {
		return false, fmt.Errorf("%q isn't a list", preToolUse)
	}
	list.Items = append(list.Items, c.entry())
	return true, nil
}
