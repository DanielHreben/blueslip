package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/jsonedit"
	"github.com/DanielHreben/blueslip/internal/setup"
)

const ourCommand = "/home/me/.local/bin/blueslip hook claude-code"

func testClaude(t *testing.T, settings string) *claudeCode {
	t.Helper()
	home := t.TempDir()
	c := newClaudeCode(Options{Home: home, Blueslip: "/home/me/.local/bin/blueslip"})
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if settings != "" {
		if err := os.WriteFile(c.settings, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: a file the test made
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLookupAndBasics(t *testing.T) {
	i, ok := Lookup(ClaudeCodeName, Options{Home: "/h", Blueslip: "/b/blueslip"})
	if !ok || i.Name() != ClaudeCodeName || i.App() != "claude" {
		t.Fatalf("lookup: %v %v", i, ok)
	}
	if _, ok := Lookup("nope", Options{}); ok {
		t.Error("found an unknown integration")
	}
	if i.Found() {
		t.Error("found Claude Code in a home that doesn't exist")
	}
	if !testClaude(t, "").Found() {
		t.Error("didn't find ~/.claude")
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/a/blueslip":       "/a/blueslip",
		"/My Apps/blueslip": "'/My Apps/blueslip'",
		"/it's/blueslip":    `'/it'\''s/blueslip'`,
		"":                  "''",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestParseHook(t *testing.T) {
	c := testClaude(t, "")
	call, err := c.ParseHook(strings.NewReader(
		`{"tool_name":"Bash","tool_input":{"command":"git push","description":"Push"},"cwd":"/r"}`))
	if err != nil || call.Command != "git push" || call.Description != "Push" || call.Dir != "/r" {
		t.Fatalf("bash: %+v %v", call, err)
	}
	if call, err := c.ParseHook(strings.NewReader(`{"tool_name":"Edit"}`)); err != nil || call.Command != "" {
		t.Fatalf("edit: %+v %v", call, err)
	}
	if _, err := c.ParseHook(strings.NewReader("nope")); err == nil {
		t.Fatal("no error for bad input")
	}
}

func TestIsOurs(t *testing.T) {
	for cmd, want := range map[string]bool{
		ourCommand:                               true,
		"blueslip hook claude-code":              true,
		"'/My Apps/blueslip' hook claude-code":   false, // a quoted path with a space splits; reported as not ours
		"/x/blueslip hook codex":                 false,
		"/x/other hook claude-code":              false,
		"/x/blueslip hook claude-code --verbose": false,
	} {
		if isOurs(cmd) != want {
			t.Errorf("%q: want %v", cmd, want)
		}
	}
}

const mixedSettings = `{
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "blueslip hook claude-code"},
                                    {"type": "command", "command": "echo mine"}]},
      {"matcher": "Edit", "hooks": [{"type": "command", "command": "lint"}]}
    ],
    "Stop": []
  }
}`

// applyAll applies the changes, which must be exactly want many.
func applyAll(t *testing.T, want int, changes []setup.Change, err error) {
	t.Helper()
	if err != nil || len(changes) != want {
		t.Fatalf("%d changes, want %d: %v", len(changes), want, err)
	}
	for _, c := range changes {
		if _, err := c.Apply(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstallReplacesAnOlderHook(t *testing.T) {
	c := testClaude(t, mixedSettings)
	if chk := c.Check(); chk.OK || !strings.Contains(chk.Detail, "older") {
		t.Fatalf("outdated check: %+v", chk)
	}
	changes, err := c.Install()
	if err != nil || len(changes) != 1 || !strings.HasPrefix(changes[0].Describe, "update") {
		t.Fatalf("install: %+v %v", changes, err)
	}
	applyAll(t, 1, changes, err)
	got := read(t, c.settings)
	for _, want := range []string{ourCommand, "echo mine", "lint", `"Stop"`} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "hook claude-code") != 1 || !c.Check().OK {
		t.Fatalf("after install:\n%s", got)
	}
	changes, err = c.Install()
	applyAll(t, 0, changes, err)
}

func TestRemoveKeepsOtherHooks(t *testing.T) {
	c := testClaude(t, mixedSettings)
	changes, err := c.Remove()
	applyAll(t, 1, changes, err)
	got := read(t, c.settings)
	if strings.Contains(got, "hook claude-code") || !strings.Contains(got, "echo mine") {
		t.Fatalf("after remove:\n%s", got)
	}
	changes, err = c.Remove()
	applyAll(t, 0, changes, err)
}

func TestRemoveTidiesEmptyLists(t *testing.T) {
	c := testClaude(t, "")
	changes, err := c.Install()
	applyAll(t, 1, changes, err)
	changes, err = c.Remove()
	applyAll(t, 1, changes, err)
	if got := read(t, c.settings); got != "{}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestUnreadableSettings(t *testing.T) {
	c := testClaude(t, "{ not json")
	if _, err := c.Install(); err == nil || !strings.Contains(err.Error(), "add this to") {
		t.Fatalf("install: %v", err)
	}
	if _, err := c.Remove(); err == nil || !strings.Contains(err.Error(), "remove the entry") {
		t.Fatalf("remove: %v", err)
	}
	if chk := c.Check(); chk.OK || !chk.WarnOnly {
		t.Fatalf("check: %+v", chk)
	}
	if err := os.Remove(c.settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(c.settings, 0o700); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	if _, err := c.state(); err == nil {
		t.Fatal("read a folder as settings")
	}
}

func TestMissingHookCheck(t *testing.T) {
	if chk := testClaude(t, "{}").Check(); chk.OK || !strings.Contains(chk.Detail, "not installed") {
		t.Fatalf("got %+v", chk)
	}
}

func TestAddRefusesOddShapes(t *testing.T) {
	c := testClaude(t, "")
	for _, body := range []string{`{"hooks": []}`, `{"hooks": {"PreToolUse": {}}}`} {
		root, err := jsonedit.Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.add(root); err == nil {
			t.Errorf("%s: no error", body)
		}
	}
	root, err := jsonedit.Parse([]byte(`{"hooks": {"PreToolUse": [{"matcher": "x", "hooks": "odd"}, {"matcher": "y"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if removeOurs(root) || len(root.Get("hooks").Get(preToolUse).Elems()) != 2 {
		t.Error("an odd entry was dropped")
	}
}

func TestApplyRefusedWritesNothing(t *testing.T) {
	c := testClaude(t, "")
	changes, err := c.Install()
	if err != nil || len(changes) != 1 {
		t.Fatal(changes, err)
	}
	if err := os.Chmod(c.dir, 0o500); err != nil { //nolint:gosec // G302: makes the folder read-only for the test
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(c.dir, 0o700); err != nil { //nolint:gosec // G302: restores the folder
			t.Error(err)
		}
	})
	if _, err := changes[0].Apply(); err == nil || !strings.Contains(err.Error(), "add this to") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "settings.json")); !os.IsNotExist(err) {
		t.Error("wrote the settings")
	}
}

func TestRemoveRefusedSaysWhatToDo(t *testing.T) {
	c := testClaude(t, mixedSettings)
	changes, err := c.Remove()
	if err != nil || len(changes) != 1 {
		t.Fatal(changes, err)
	}
	if err := os.WriteFile(c.settings, []byte("{ not json"), 0o600); err != nil { // broken after the plan was made
		t.Fatal(err)
	}
	if _, err := changes[0].Apply(); err == nil || !strings.Contains(err.Error(), "remove the entry") {
		t.Fatalf("got %v", err)
	}
	if got := read(t, c.settings); got != "{ not json" {
		t.Errorf("settings changed: %q", got)
	}
}
